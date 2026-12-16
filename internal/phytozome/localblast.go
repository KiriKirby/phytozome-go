package phytozome

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/KiriKirby/phytozome-go/internal/appfs"
	"github.com/KiriKirby/phytozome-go/internal/localblast"
	"github.com/KiriKirby/phytozome-go/internal/model"
)

const phytozomeBundleBaseURL = "https://portal.nersc.gov/cfs/plant/phytozome_bundle/"

func (c *Client) submitPhytozomeLocalBlast(ctx context.Context, req model.BlastRequest) (model.BlastJob, error) {
	program := strings.ToLower(strings.TrimSpace(req.Program))
	program = strings.TrimPrefix(program, "local:")
	if program != "blastp" && program != "blastx" && program != "blastn" && program != "tblastn" {
		return model.BlastJob{}, fmt.Errorf("unsupported Phytozome BLAST+ program %q", req.Program)
	}
	if strings.TrimSpace(req.Sequence) == "" {
		return model.BlastJob{}, fmt.Errorf("BLAST query sequence is empty")
	}
	fastaURL, err := c.phytozomeBlastFASTAURL(ctx, req.Species, program, req.TargetType)
	if err != nil {
		return model.BlastJob{}, err
	}
	cacheDir, err := appfs.CacheDir("phytozome", "localblast")
	if err != nil {
		return model.BlastJob{}, err
	}
	fastaPath, err := c.downloadPhytozomeBlastFASTA(ctx, fastaURL, cacheDir)
	if err != nil {
		return model.BlastJob{}, err
	}
	dbType := "prot"
	if program == "blastn" || program == "tblastn" {
		dbType = "nucl"
	}
	dbPrefix, err := localblast.CachePrefix(cacheDir, fastaURL, dbType)
	if err != nil {
		return model.BlastJob{}, err
	}
	request := req
	request.Program = program
	request.EValue = phytozomeLocalEValue(request.EValue)
	request.WordLength = phytozomeLocalWordLength(request.WordLength, program)
	if request.AlignmentsToShow <= 0 {
		request.AlignmentsToShow = model.LocalBlastMaxTargets(request.AlignmentsToShow)
	}
	request.Sequence = ensurePhytozomeFASTA(request.Sequence)
	xmlBytes, err := localblast.RunXML(ctx, request, fastaPath, dbPrefix, dbType)
	if err != nil {
		return model.BlastJob{}, err
	}
	rows, err := parseBlastRows(string(xmlBytes))
	if err != nil {
		return model.BlastJob{}, err
	}
	queryID := "query"
	for index := range rows {
		rows[index].SourceDatabase = "phytozome"
		rows[index].BlastProgram = strings.ToUpper(program)
		// The selected release is authoritative for every hit in this local
		// database. Current FASTA deflines no longer embed a JBrowse species
		// label, and their trailing release ID is not a substitute for the UI
		// species name.
		rows[index].JBrowseName = req.Species.JBrowseName
		rows[index].TargetID = req.Species.ProteomeID
		rows[index].Species = req.Species.DisplayLabel()
		if (program == "blastn" || program == "tblastn") && rows[index].TargetID > 0 {
			rows[index] = normalizePhytozomeGenomeHitID(rows[index])
		}
		if rows[index].SequenceID == "" {
			rows[index].SequenceID = rows[index].Protein
		}
		if rows[index].TranscriptID == "" {
			rows[index].TranscriptID = rows[index].SequenceID
		}
		if rows[index].GeneReportURL == "" {
			if meta := parseHitDefinition(rows[index].Defline); meta.GeneID != "" {
				rows[index].GeneReportURL = phytozomeGeneReportURL(req.Species.JBrowseName, meta.GeneID)
			}
		}
		if rows[index].QueryID != "" {
			queryID = rows[index].QueryID
		}
	}
	sum := sha256.Sum256([]byte(fastaURL + "\x00" + program + "\x00" + request.Sequence))
	jobID := "local-phytozome-" + hex.EncodeToString(sum[:12])
	result := model.BlastResult{JobID: jobID, Message: "Local BLAST+ completed", RawXML: string(xmlBytes), Rows: rows}
	if queryID != "" {
		result.UserOptions = fmt.Sprintf("program=%s; database=%s", program, fastaURL)
	}
	c.mu.Lock()
	if c.localBlastResults == nil {
		c.localBlastResults = make(map[string]model.BlastResult)
	}
	c.localBlastResults[jobID] = result
	c.mu.Unlock()
	return model.BlastJob{JobID: jobID, Message: result.Message}, nil
}

func phytozomeGeneReportURL(jbrowseName, geneID string) string {
	jbrowseName = strings.TrimSpace(jbrowseName)
	geneID = strings.TrimSpace(geneID)
	if jbrowseName == "" || geneID == "" {
		return ""
	}
	return "https://phytozome-next.jgi.doe.gov/report/gene/" + url.PathEscape(jbrowseName) + "/" + url.PathEscape(geneID)
}

func normalizePhytozomeGenomeHitID(row model.BlastResultRow) model.BlastResultRow {
	appendProteome := func(value string) string {
		value = strings.TrimSpace(value)
		suffix := "_" + strconv.Itoa(row.TargetID)
		if value != "" && !strings.HasSuffix(value, suffix) {
			return value + suffix
		}
		return value
	}
	row.Protein = appendProteome(row.Protein)
	row.SubjectID = appendProteome(row.SubjectID)
	row.SequenceID = appendProteome(row.SequenceID)
	row.TranscriptID = appendProteome(row.TranscriptID)
	return row
}

func phytozomeLocalEValue(value string) string {
	return model.LocalBlastEValue(value)
}

func phytozomeLocalWordLength(value, program string) string {
	return model.LocalBlastWordLength(value, program)
}

func ensurePhytozomeFASTA(sequence string) string {
	sequence = strings.TrimSpace(sequence)
	if strings.HasPrefix(sequence, ">") {
		return sequence
	}
	return ">query\n" + strings.Join(strings.Fields(sequence), "") + "\n"
}

func (c *Client) phytozomeBlastFASTAURL(ctx context.Context, species model.SpeciesCandidate, program, targetType string) (string, error) {
	folder := ""
	baseURL, _ := url.Parse(phytozomeBundleBaseURL)
	var entry *downloadCatalogEntry
	if home, fetchErr := c.fetchHomePage(ctx); fetchErr == nil {
		if catalogBase, entries, catalogErr := extractDownloadCatalog(home); catalogErr == nil {
			for i := range entries {
				if strings.EqualFold(entries[i].Folder+"_"+strconv.Itoa(species.ProteomeID), strings.TrimSpace(species.JBrowseName)) {
					entry = &entries[i]
					baseURL = catalogBase
					break
				}
			}
		}
	}
	if entry == nil {
		target, targetErr := c.targetRecordForSpecies(ctx, species)
		if targetErr != nil {
			return "", targetErr
		}
		folder = phytozomeBundleFolder(target)
		if folder == "" {
			return "", fmt.Errorf("Phytozome target %s does not expose a bundle folder", species.DisplayLabel())
		}
	}
	if entry == nil {
		entry = &downloadCatalogEntry{Folder: folder, Annotation: ""}
	}
	directoryURL := baseURL.ResolveReference(&url.URL{Path: path.Join(baseURL.Path, entry.Folder) + "/"})
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, directoryURL.String(), nil)
	if err != nil {
		return "", err
	}
	response, err := c.doPhytozomeGET(ctx, request.URL.String())
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Phytozome FASTA listing returned %s", response.Status)
	}
	listing, err := readLimited(response.Body, maxPhytozomeHTMLBytes, "BLAST FASTA directory")
	if err != nil {
		return "", err
	}
	proteomeMarker := fmt.Sprintf("_%d_", species.ProteomeID)
	wantedFolder := normalizeDownloadToken(entry.Folder)
	var candidates []string
	for _, match := range downloadHrefPattern.FindAllSubmatch(listing, -1) {
		if len(match) < 2 {
			continue
		}
		href := html.UnescapeString(string(match[1]))
		parsed, parseErr := url.Parse(href)
		if parseErr != nil {
			continue
		}
		name := strings.ToLower(path.Base(parsed.Path))
		proteomeAt := strings.Index(name, proteomeMarker)
		if proteomeAt < 0 || !strings.HasSuffix(name, ".gz") {
			continue
		}
		// Some first-party releases insert separators into the file stem even
		// though the directory uses the catalogue shortName (for example,
		// NtabacumvarNtaSR1 vs Ntabacumvar_NtaSR1). Match the normalized stem
		// before the exact proteome ID so the selected release is still pinned.
		fileFolder := normalizeDownloadToken(name[:proteomeAt])
		if fileFolder != wantedFolder {
			continue
		}
		if (program == "blastp" || program == "blastx") && strings.Contains(name, "protein") {
			candidates = append(candidates, directoryURL.ResolveReference(parsed).String())
		}
		if (program == "blastn" || program == "tblastn") && phytozomeNucleotideFile(name, program, targetType) {
			candidates = append(candidates, directoryURL.ResolveReference(parsed).String())
		}
	}
	if len(candidates) == 0 {
		return "", fmt.Errorf("no Phytozome FASTA file found for %s (%s)", species.DisplayLabel(), program)
	}
	// Phytozome's BLAST proteome uses all translated protein records, including
	// alternate transcripts. Do not substitute the primary-transcript-only
	// download: its smaller search space changes E-values and hit cutoffs.
	sort.SliceStable(candidates, func(i, j int) bool {
		return phytozomeFASTAURLScore(candidates[i], program, targetType) > phytozomeFASTAURLScore(candidates[j], program, targetType)
	})
	return candidates[0], nil
}

func (c *Client) targetRecordForSpecies(ctx context.Context, species model.SpeciesCandidate) (targetRecord, error) {
	c.mu.RLock()
	for _, record := range c.targetRecordsCache {
		if targetRecordMatchesSpecies(record, species) {
			c.mu.RUnlock()
			return record, nil
		}
	}
	c.mu.RUnlock()

	records, err := c.fetchTargetRecords(ctx)
	if err != nil {
		return targetRecord{}, fmt.Errorf("resolve Phytozome FASTA bundle for %s: %w", species.DisplayLabel(), err)
	}
	c.mu.Lock()
	c.targetRecordsCache = cloneTargetRecords(records)
	c.mu.Unlock()
	for _, record := range records {
		if targetRecordMatchesSpecies(record, species) {
			return record, nil
		}
	}
	return targetRecord{}, fmt.Errorf("Phytozome target record was not found for %s (proteome %d)", species.DisplayLabel(), species.ProteomeID)
}

func targetRecordMatchesSpecies(record targetRecord, species model.SpeciesCandidate) bool {
	if species.ProteomeID > 0 && record.ProteomeID == species.ProteomeID {
		return true
	}
	return strings.TrimSpace(species.JBrowseName) != "" && strings.EqualFold(record.Attributes.JBrowseName, species.JBrowseName)
}

func phytozomeBundleFolder(record targetRecord) string {
	// These current releases use a historical bundle folder that differs from
	// the SPA shortName. Keep the same first-party mapping embedded by Phytozome.
	overrides := map[int]string{
		561: "Cillinoinensislakota",
		562: "Cillinoinensiselliott",
		570: "GhirsutumCSX8303",
		688: "PmaximowicziixnigraNM6",
		790: "AtequilanavarWebersBlueHAP1",
		791: "AtequilanavarWebersBlueHAP2",
		858: "CavellanaHAP1",
		859: "CavellanaHAP2",
		924: "AtequilanavarWebersBlueHAP1",
	}
	if folder := strings.TrimSpace(overrides[record.ProteomeID]); folder != "" {
		return folder
	}
	return strings.TrimSpace(record.BundleFolder)
}

func phytozomeFASTAURLScore(rawURL, program, targetType string) int {
	name := strings.ToLower(path.Base(rawURL))
	score := 0
	if (program == "blastp" || program == "blastx") && strings.Contains(name, ".protein.fa.gz") && !strings.Contains(name, "primarytranscriptonly") {
		score += 100
	}
	if (program == "blastn" || program == "tblastn") && strings.Contains(strings.ToLower(targetType), "genome") &&
		!strings.Contains(name, "cds") && !strings.Contains(name, "transcript") && !strings.Contains(name, "protein") {
		score += 100
	}
	if strings.Contains(name, "cds_primarytranscriptonly") || strings.Contains(name, "transcript_primarytranscriptonly") {
		score += 20
	}
	return score
}

func phytozomeNucleotideFile(name, program, targetType string) bool {
	targetType = strings.ToLower(strings.TrimSpace(targetType))
	if strings.Contains(targetType, "genome") {
		return (strings.HasSuffix(name, ".fa.gz") || strings.HasSuffix(name, ".fasta.gz")) &&
			!strings.Contains(name, "protein") && !strings.Contains(name, "cds") &&
			!strings.Contains(name, "transcript") && !strings.Contains(name, "gff")
	}
	if strings.Contains(name, "cds") {
		return true
	}
	return program == "blastn" && (strings.Contains(name, "transcript") || strings.Contains(name, "rna"))
}

func (c *Client) downloadPhytozomeBlastFASTA(ctx context.Context, rawURL, cacheDir string) (string, error) {
	value, err, _ := c.sf.Do("phytozome-local-blast-fasta:"+rawURL, func() (any, error) {
		return c.downloadPhytozomeBlastFASTASingle(ctx, rawURL, cacheDir)
	})
	if err != nil {
		return "", err
	}
	return value.(string), nil
}

func (c *Client) downloadPhytozomeBlastFASTASingle(ctx context.Context, rawURL, cacheDir string) (string, error) {
	sum := sha256.Sum256([]byte(rawURL))
	base := hex.EncodeToString(sum[:12])
	compressed := filepath.Join(cacheDir, base+".fasta.gz")
	plain := filepath.Join(cacheDir, base+".fasta")
	if info, err := os.Stat(plain); err == nil && info.Size() > 0 {
		return plain, nil
	}
	if info, err := os.Stat(compressed); err != nil || info.Size() == 0 {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return "", err
		}
		response, err := c.doPhytozomeGET(ctx, request.URL.String())
		if err != nil {
			return "", err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return "", fmt.Errorf("download Phytozome FASTA returned %s", response.Status)
		}
		tmp := compressed + ".part"
		out, err := os.Create(tmp)
		if err != nil {
			return "", err
		}
		_, copyErr := io.Copy(out, response.Body)
		closeErr := out.Close()
		if copyErr != nil {
			_ = os.Remove(tmp)
			return "", copyErr
		}
		if closeErr != nil {
			_ = os.Remove(tmp)
			return "", closeErr
		}
		if err := os.Rename(tmp, compressed); err != nil {
			return "", err
		}
	}
	input, err := os.Open(compressed)
	if err != nil {
		return "", err
	}
	reader, err := gzip.NewReader(input)
	if err != nil {
		_ = input.Close()
		return "", err
	}
	tmp := plain + ".part"
	output, err := os.Create(tmp)
	if err != nil {
		_ = reader.Close()
		_ = input.Close()
		return "", err
	}
	_, copyErr := io.Copy(output, reader)
	readerErr := reader.Close()
	inputErr := input.Close()
	outputErr := output.Close()
	if copyErr != nil || readerErr != nil || inputErr != nil || outputErr != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("decompress Phytozome FASTA: %v", firstError(copyErr, readerErr, inputErr, outputErr))
	}
	if err := os.Rename(tmp, plain); err != nil {
		return "", err
	}
	return plain, nil
}

func (c *Client) doPhytozomeGET(ctx context.Context, rawURL string) (*http.Response, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		response, err := c.baseHTTP.Do(request)
		if err == nil && (response.StatusCode < 500 && response.StatusCode != http.StatusRequestTimeout && response.StatusCode != http.StatusTooManyRequests || attempt == 2) {
			return response, nil
		}
		if response != nil {
			_ = response.Body.Close()
		}
		lastErr = err
		if lastErr == nil {
			lastErr = fmt.Errorf("temporary HTTP status %s", response.Status)
		}
		if attempt < 2 {
			timer := time.NewTimer(time.Duration(attempt+1) * 750 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
	}
	return nil, lastErr
}

func firstError(errors ...error) error {
	for _, err := range errors {
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) waitForLocalBlastResult(jobID string) (model.BlastResult, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	result, ok := c.localBlastResults[jobID]
	return result, ok
}
