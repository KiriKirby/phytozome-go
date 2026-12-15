// The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0);
// you may not use this file except in compliance with the License. You may obtain a copy of the License at
// https://opensource.org/license/CPAL-1.0. Software distributed under the License is distributed on an "AS IS"
// basis, WITHOUT WARRANTY OF ANY KIND, either express or implied. The Original Code is phytozome GO. The
// Initial Developer is wangsychn. All portions of the code written by wangsychn are Copyright (c) 2026
// wangsychn. All Rights Reserved. Contributor(s): .

package phytozome

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/KiriKirby/phytozome-go/internal/jsoncompat"
	"github.com/KiriKirby/phytozome-go/internal/model"
	"github.com/KiriKirby/phytozome-go/internal/searchengine/phytozomekeyword"
)

const (
	blastSubmitURL   = "https://phytozome-next.jgi.doe.gov/api/blast/submit/sequence"
	blastResultsBase = "https://phytozome-next.jgi.doe.gov/api/blast/results/"
)

var (
	keywordPlusQualifierPattern = regexp.MustCompile(`\s+\+\s+`)
	keywordWhitespacePattern    = regexp.MustCompile(`\s+`)
)

type submitResponse struct {
	Code    jsoncompat.Int    `json:"code"`
	JobID   jsoncompat.String `json:"job_id"`
	Message string            `json:"message"`
}

type resultsResponse struct {
	Code    jsoncompat.Int    `json:"code"`
	JobID   jsoncompat.String `json:"job_id"`
	Message string            `json:"message"`
	Data    struct {
		UserOptions string `json:"userOptions"`
		Results     string `json:"results"`
		Hash        string `json:"hash"`
		ZUID        string `json:"zuid"`
	} `json:"data"`
}

type blastOutput struct {
	Program    string             `xml:"BlastOutput_program"`
	QueryID    string             `xml:"BlastOutput_query-def"`
	QueryLen   int                `xml:"BlastOutput_query-len"`
	Iterations blastIterationsXML `xml:"BlastOutput_iterations"`
}

type blastIterationsXML struct {
	Items []blastIterationXML `xml:"Iteration"`
}

type blastIterationXML struct {
	IterNum  int          `xml:"Iteration_iter-num"`
	QueryID  string       `xml:"Iteration_query-def"`
	QueryLen int          `xml:"Iteration_query-len"`
	Hits     blastHitsXML `xml:"Iteration_hits"`
	Message  string       `xml:"Iteration_message"`
}

type blastHitsXML struct {
	Items []blastHitXML `xml:"Hit"`
}

type blastHitXML struct {
	Num       int          `xml:"Hit_num"`
	Def       string       `xml:"Hit_def"`
	Accession string       `xml:"Hit_accession"`
	Length    int          `xml:"Hit_len"`
	HSPs      blastHSPsXML `xml:"Hit_hsps"`
}

type blastHSPsXML struct {
	Items []blastHSPXML `xml:"Hsp"`
}

type blastHSPXML struct {
	Num        int     `xml:"Hsp_num"`
	Bitscore   float64 `xml:"Hsp_bit-score"`
	EValue     string  `xml:"Hsp_evalue"`
	QueryFrom  int     `xml:"Hsp_query-from"`
	QueryTo    int     `xml:"Hsp_query-to"`
	HitFrom    int     `xml:"Hsp_hit-from"`
	HitTo      int     `xml:"Hsp_hit-to"`
	QueryFrame int     `xml:"Hsp_query-frame"`
	HitFrame   int     `xml:"Hsp_hit-frame"`
	Identity   int     `xml:"Hsp_identity"`
	Positive   int     `xml:"Hsp_positive"`
	Gaps       int     `xml:"Hsp_gaps"`
	AlignLen   int     `xml:"Hsp_align-len"`
	QuerySeq   string  `xml:"Hsp_qseq"`
	HitSeq     string  `xml:"Hsp_hseq"`
}

type geneRecord = phytozomekeyword.GeneRecord
type geneOrganismInfo = phytozomekeyword.GeneOrganismInfo
type geneTranscript = phytozomekeyword.GeneTranscript

type proteinSequenceResponse []struct {
	Uniquename string `json:"uniquename"`
	Name       string `json:"name"`
	Organism   string `json:"organism"`
	GenomeID   string `json:"phytozome_genome_id"`
	Residues   string `json:"residues"`
}

type esSearchResponse struct {
	Hits struct {
		Hits []struct {
			Source geneRecord `json:"_source"`
		} `json:"hits"`
	} `json:"hits"`
}

func (c *Client) SubmitBlast(ctx context.Context, req model.BlastRequest) (model.BlastJob, error) {
	// Phytozome now uses the same NCBI BLAST+ runtime as other local targets.
	return c.submitPhytozomeLocalBlast(ctx, req)
}

func (c *Client) submitPhytozomeRemoteBlast(ctx context.Context, req model.BlastRequest) (model.BlastJob, error) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	fields := map[string]string{
		"targets":          strconv.Itoa(req.Species.ProteomeID),
		"targetType":       req.TargetType,
		"program":          req.Program,
		"eValue":           req.EValue,
		"comparisonMatrix": req.ComparisonMatrix,
		"wordLength":       normalizeWordLength(req.WordLength),
		"alignmentsToShow": strconv.Itoa(req.AlignmentsToShow),
		"allowGaps":        boolString(req.AllowGaps),
		"filterQuery":      boolString(req.FilterQuery),
	}
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			return model.BlastJob{}, fmt.Errorf("write blast field %s: %w", key, err)
		}
	}
	if err := writeSequenceField(writer, req.Sequence); err != nil {
		return model.BlastJob{}, err
	}
	if err := writer.Close(); err != nil {
		return model.BlastJob{}, fmt.Errorf("close multipart writer: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, blastSubmitURL, body)
	if err != nil {
		return model.BlastJob{}, fmt.Errorf("create blast submit request: %w", err)
	}
	httpReq.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := c.baseHTTP.Do(httpReq)
	if err != nil {
		return model.BlastJob{}, fmt.Errorf("submit blast: %w", err)
	}
	defer resp.Body.Close()

	payload, err := readLimited(resp.Body, maxPhytozomeJSONBytes, "blast submit response")
	if err != nil {
		return model.BlastJob{}, fmt.Errorf("read blast submit response: %w", err)
	}

	var submitted submitResponse
	if err := json.Unmarshal(payload, &submitted); err != nil {
		return model.BlastJob{}, fmt.Errorf("decode blast submit response: %w", err)
	}
	if int(submitted.Code) != http.StatusCreated {
		return model.BlastJob{}, fmt.Errorf("submit blast: code %d message %s", submitted.Code, submitted.Message)
	}
	jobID := strings.TrimSpace(string(submitted.JobID))
	if jobID == "" || jobID == "0" {
		return model.BlastJob{}, fmt.Errorf("submit blast: response missing a valid job_id")
	}

	return model.BlastJob{
		JobID:   jobID,
		Message: submitted.Message,
	}, nil
}

func (c *Client) WaitForBlastResults(ctx context.Context, jobID string, pollInterval time.Duration, timeout time.Duration) (model.BlastResult, error) {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(jobID)), "local-phytozome-") {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return model.BlastResult{}, err
			}
		}
		if result, ok := c.waitForLocalBlastResult(jobID); ok {
			return result, nil
		}
		return model.BlastResult{}, fmt.Errorf("local Phytozome BLAST result %q is not available in this process", jobID)
	}
	if pollInterval <= 0 {
		pollInterval = 3 * time.Second
	}
	waitCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		waitCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	if waitCtx == nil {
		waitCtx = context.Background()
	}

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		result, ready, err := c.fetchBlastResult(waitCtx, jobID)
		if err != nil {
			return model.BlastResult{}, err
		}
		if ready {
			return result, nil
		}

		select {
		case <-waitCtx.Done():
			return model.BlastResult{}, fmt.Errorf("wait for blast results: %w", waitCtx.Err())
		case <-ticker.C:
		}
	}
}

func (c *Client) fetchBlastResult(ctx context.Context, jobID string) (model.BlastResult, bool, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, blastResultsBase+jobID, nil)
	if err != nil {
		return model.BlastResult{}, false, fmt.Errorf("create blast results request: %w", err)
	}

	resp, err := c.baseHTTP.Do(httpReq)
	if err != nil {
		return model.BlastResult{}, false, fmt.Errorf("get blast results: %w", err)
	}
	defer resp.Body.Close()

	payload, err := readLimited(resp.Body, maxPhytozomeJSONBytes, "blast results response")
	if err != nil {
		return model.BlastResult{}, false, fmt.Errorf("read blast results response: %w", err)
	}

	var results resultsResponse
	if err := json.Unmarshal(payload, &results); err != nil {
		return model.BlastResult{}, false, fmt.Errorf("decode blast results response: %w", err)
	}

	code := int(results.Code)
	responseJobID := strings.TrimSpace(string(results.JobID))
	if responseJobID != "" && responseJobID != strings.TrimSpace(jobID) {
		return model.BlastResult{}, false, fmt.Errorf("blast results: response job_id %q does not match requested job_id %q", responseJobID, jobID)
	}
	if code == http.StatusAccepted {
		return model.BlastResult{JobID: jobID, Message: results.Message}, false, nil
	}
	if blastResultsPending(code, results.Message) {
		return model.BlastResult{JobID: jobID, Message: results.Message}, false, nil
	}
	if code != http.StatusOK {
		return model.BlastResult{}, false, fmt.Errorf("blast results: code %d message %s", results.Code, results.Message)
	}

	parsedRows, err := parseBlastRows(results.Data.Results)
	if err != nil {
		return model.BlastResult{}, false, err
	}

	return model.BlastResult{
		JobID:       jobID,
		Message:     results.Message,
		UserOptions: results.Data.UserOptions,
		RawXML:      results.Data.Results,
		Hash:        results.Data.Hash,
		ZUID:        results.Data.ZUID,
		Rows:        parsedRows,
	}, true, nil
}

func blastResultsPending(code int, message string) bool {
	if code == http.StatusAccepted {
		return true
	}
	if code != http.StatusInternalServerError {
		return false
	}

	message = strings.ToLower(strings.TrimSpace(message))
	return strings.Contains(message, "incomplete") || strings.Contains(message, "couldn't find those results")
}

func parseBlastRows(rawXML string) ([]model.BlastResultRow, error) {
	var output blastOutput
	decoder := xml.NewDecoder(strings.NewReader(rawXML))
	decoder.CharsetReader = func(label string, input io.Reader) (io.Reader, error) {
		// NCBI BLAST+ emits XML declarations with US-ASCII. Go's XML decoder
		// requires an explicit charset hook even though ASCII is UTF-8's subset.
		if strings.EqualFold(strings.TrimSpace(label), "US-ASCII") || strings.EqualFold(strings.TrimSpace(label), "ASCII") {
			return input, nil
		}
		return nil, fmt.Errorf("unsupported BLAST XML charset %q", label)
	}
	if err := decoder.Decode(&output); err != nil {
		return nil, fmt.Errorf("parse blast xml: %w", err)
	}

	rows := make([]model.BlastResultRow, 0, 32)
	for _, iteration := range output.Iterations.Items {
		queryID := strings.TrimSpace(iteration.QueryID)
		if queryID == "" {
			queryID = strings.TrimSpace(output.QueryID)
		}
		queryLen := iteration.QueryLen
		if queryLen == 0 {
			queryLen = output.QueryLen
		}

		for _, hit := range iteration.Hits.Items {
			meta := parseHitDefinition(hit.Def)
			meta.SequenceID = parseBlastHitSequenceID(meta, hit.Accession)
			proteinID := meta.SequenceID
			if accession := strings.TrimSpace(hit.Accession); accession != "" {
				proteinID = accession
			}

			for _, hsp := range hit.HSPs.Items {
				row := model.BlastResultRow{
					SourceDatabase:  "phytozome",
					HitNumber:       hit.Num,
					HSPNumber:       hsp.Num,
					Protein:         proteinID,
					SubjectID:       proteinID,
					Species:         meta.SpeciesLabel,
					EValue:          hsp.EValue,
					PercentIdentity: percentIdentity(hsp.Identity, hsp.AlignLen),
					AlignLength:     hsp.AlignLen,
					Strands:         strandText(hsp.QueryFrame, hsp.HitFrame),
					QueryID:         queryID,
					QueryFrom:       hsp.QueryFrom,
					QueryTo:         hsp.QueryTo,
					TargetFrom:      hsp.HitFrom,
					TargetTo:        hsp.HitTo,
					Bitscore:        hsp.Bitscore,
					Identical:       hsp.Identity,
					Mismatches:      blastMismatchCount(hsp),
					GapOpenings:     blastGapOpeningCount(hsp),
					Positives:       hsp.Positive,
					Gaps:            hsp.Gaps,
					QueryLength:     queryLen,
					TargetLength:    hit.Length,
					JBrowseName:     meta.JBrowseName,
					TargetID:        meta.TargetID,
					SequenceID:      meta.SequenceID,
					TranscriptID:    meta.TranscriptID,
					Defline:         meta.Defline,
				}
				rows = append(rows, row)
			}
		}
	}

	return rows, nil
}

func parseBlastHitSequenceID(meta hitMeta, accession string) string {
	if sequenceID := strings.TrimSpace(meta.SequenceID); sequenceID != "" && !strings.Contains(sequenceID, "=") {
		return sequenceID
	}
	return strings.TrimSpace(accession)
}

type hitMeta struct {
	SpeciesLabel string
	JBrowseName  string
	TargetID     int
	SequenceID   string
	TranscriptID string
	GeneID       string
	Defline      string
}

func parseHitDefinition(hitDef string) hitMeta {
	hitDef = strings.TrimSpace(hitDef)
	parts := strings.Split(hitDef, "|")
	meta := hitMeta{SpeciesLabel: hitDef, Defline: hitDef}
	if len(parts) >= 5 {
		meta.JBrowseName = parts[0]
		meta.TargetID, _ = strconv.Atoi(parts[1])
		meta.SequenceID = parts[2]
		meta.TranscriptID = parts[3]
		meta.Defline = parts[4]
		meta.SpeciesLabel = strings.ReplaceAll(parts[0], "__", ".")
		return meta
	}

	// Current Phytozome release FASTA records use a NCBI-compatible defline:
	// the first token is the sequence accession, followed by key=value fields.
	// Preserve legacy pipe-format support above for remote service XML and older
	// cached BLAST XML, but never interpret the current metadata string as a
	// species name.
	fields := strings.Fields(hitDef)
	if len(fields) == 0 {
		return meta
	}
	meta.SequenceID = strings.TrimSpace(fields[0])
	hasMetadata := false
	for _, field := range fields[1:] {
		key, value, ok := strings.Cut(field, "=")
		if !ok || strings.TrimSpace(value) == "" {
			continue
		}
		hasMetadata = true
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "transcript":
			meta.TranscriptID = strings.TrimSpace(value)
		case "locus":
			meta.GeneID = strings.TrimSpace(value)
		case "id":
			if proteomeID := phytozomeProteomeIDFromSequenceMetadata(value); proteomeID > 0 {
				meta.TargetID = proteomeID
			}
		}
	}
	if hasMetadata {
		meta.SpeciesLabel = ""
	}
	return meta
}

func phytozomeProteomeIDFromSequenceMetadata(value string) int {
	value = strings.TrimSpace(value)
	separator := strings.LastIndexByte(value, '.')
	if separator < 0 || separator == len(value)-1 {
		return 0
	}
	proteomeID, _ := strconv.Atoi(value[separator+1:])
	if proteomeID < 1 {
		return 0
	}
	return proteomeID
}

func blastMismatchCount(hsp blastHSPXML) int {
	if hsp.QuerySeq == "" || hsp.HitSeq == "" {
		return 0
	}
	length := min(len(hsp.QuerySeq), len(hsp.HitSeq))
	mismatches := 0
	for index := 0; index < length; index++ {
		queryResidue, hitResidue := hsp.QuerySeq[index], hsp.HitSeq[index]
		if queryResidue == '-' || hitResidue == '-' {
			continue
		}
		if queryResidue != hitResidue {
			mismatches++
		}
	}
	return mismatches
}

func blastGapOpeningCount(hsp blastHSPXML) int {
	if hsp.QuerySeq == "" || hsp.HitSeq == "" {
		return 0
	}
	length := min(len(hsp.QuerySeq), len(hsp.HitSeq))
	gapOpenings := 0
	queryGap, hitGap := false, false
	for index := 0; index < length; index++ {
		queryIsGap, hitIsGap := hsp.QuerySeq[index] == '-', hsp.HitSeq[index] == '-'
		if queryIsGap && !queryGap {
			gapOpenings++
		}
		if hitIsGap && !hitGap {
			gapOpenings++
		}
		queryGap, hitGap = queryIsGap, hitIsGap
	}
	return gapOpenings
}

func percentIdentity(identity int, alignLen int) float64 {
	if alignLen == 0 {
		return 0
	}
	return float64(identity) * 100 / float64(alignLen)
}

func strandText(queryFrame int, hitFrame int) string {
	return frameDirection(queryFrame) + "/" + frameDirection(hitFrame)
}

func frameDirection(frame int) string {
	switch {
	case frame < 0:
		return "-"
	case frame > 0:
		return "+"
	default:
		return "0"
	}
}

func normalizeWordLength(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), "default") {
		return "0"
	}
	return strings.TrimSpace(value)
}

func boolString(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

func writeSequenceField(writer *multipart.Writer, sequence string) error {
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="sequence"`)
	part, err := writer.CreatePart(header)
	if err != nil {
		return fmt.Errorf("create sequence field: %w", err)
	}
	if _, err := io.Copy(part, strings.NewReader(sequence)); err != nil {
		return fmt.Errorf("write sequence field: %w", err)
	}
	return nil
}

func (c *Client) FetchGeneByProtein(ctx context.Context, proteomeID int, proteinID string) (geneRecord, error) {
	requestURL := fmt.Sprintf("https://phytozome-next.jgi.doe.gov/api/db/gene_%d?protein=%s", proteomeID, url.QueryEscape(strings.TrimSpace(proteinID)))
	return c.fetchGeneRecord(ctx, requestURL, fmt.Sprintf("protein %s in proteome %d", proteinID, proteomeID))
}

func (c *Client) FetchUniProtAccessions(ctx context.Context, targetID int, proteinID string) ([]string, error) {
	gene, err := c.FetchGeneByProtein(ctx, targetID, proteinID)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, 2)
	seen := make(map[string]struct{})
	for _, transcript := range gene.Transcripts {
		if strings.TrimSpace(proteinID) != "" && !strings.EqualFold(strings.TrimSpace(transcript.Protein), strings.TrimSpace(proteinID)) && !strings.EqualFold(strings.TrimSpace(transcript.PrimaryIdentifier), strings.TrimSpace(proteinID)) {
			continue
		}
		for _, value := range transcript.Uniprot {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			if idx := strings.LastIndex(value, ":"); idx >= 0 {
				value = strings.TrimSpace(value[idx+1:])
			}
			value = strings.Trim(value, ";, ")
			if value == "" {
				continue
			}
			key := strings.ToUpper(value)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, value)
		}
	}
	if len(out) == 0 {
		for _, transcript := range gene.Transcripts {
			for _, value := range transcript.Uniprot {
				value = strings.TrimSpace(value)
				if value == "" {
					continue
				}
				if idx := strings.LastIndex(value, ":"); idx >= 0 {
					value = strings.TrimSpace(value[idx+1:])
				}
				value = strings.Trim(value, ";, ")
				if value == "" {
					continue
				}
				key := strings.ToUpper(value)
				if _, ok := seen[key]; ok {
					continue
				}
				seen[key] = struct{}{}
				out = append(out, value)
			}
		}
	}
	return out, nil
}

func (c *Client) FetchGeneByGeneID(ctx context.Context, proteomeID int, geneID string) (geneRecord, error) {
	requestURL := fmt.Sprintf("https://phytozome-next.jgi.doe.gov/api/db/gene_%d?gene=%s", proteomeID, url.QueryEscape(strings.TrimSpace(geneID)))
	return c.fetchGeneRecord(ctx, requestURL, fmt.Sprintf("gene %s in proteome %d", geneID, proteomeID))
}

func (c *Client) FetchGeneByTranscript(ctx context.Context, proteomeID int, transcriptID string) (geneRecord, error) {
	requestURL := fmt.Sprintf("https://phytozome-next.jgi.doe.gov/api/db/gene_%d?transcript=%s", proteomeID, url.QueryEscape(strings.TrimSpace(transcriptID)))
	return c.fetchGeneRecord(ctx, requestURL, fmt.Sprintf("transcript %s in proteome %d", transcriptID, proteomeID))
}

func (c *Client) fetchGeneRecord(ctx context.Context, requestURL string, description string) (geneRecord, error) {
	c.mu.RLock()
	if cached, ok := c.geneRecordCache[requestURL]; ok {
		c.mu.RUnlock()
		return cached, nil
	}
	c.mu.RUnlock()
	if cached, ok := readCachedJSON[geneRecord]("gene-records", requestURL); ok && cached.ID != "" {
		c.mu.Lock()
		c.geneRecordCache[requestURL] = cached
		c.mu.Unlock()
		return cached, nil
	}

	value, err, _ := c.sf.Do("gene:"+requestURL, func() (any, error) {
		c.mu.RLock()
		if cached, ok := c.geneRecordCache[requestURL]; ok {
			c.mu.RUnlock()
			return cached, nil
		}
		c.mu.RUnlock()
		if cached, ok := readCachedJSON[geneRecord]("gene-records", requestURL); ok && cached.ID != "" {
			c.mu.Lock()
			c.geneRecordCache[requestURL] = cached
			c.mu.Unlock()
			return cached, nil
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
		if err != nil {
			return geneRecord{}, fmt.Errorf("create gene request: %w", err)
		}

		resp, err := c.baseHTTP.Do(req)
		if err != nil {
			return geneRecord{}, fmt.Errorf("fetch gene record for %s: %w", description, err)
		}
		defer resp.Body.Close()

		if resp.StatusCode == http.StatusNoContent {
			return geneRecord{}, fmt.Errorf("no gene record for %s", description)
		}
		if resp.StatusCode != http.StatusOK {
			body := readShortErrorBody(resp.Body)
			return geneRecord{}, fmt.Errorf("fetch gene record for %s: status %s body %s", description, resp.Status, strings.TrimSpace(string(body)))
		}

		var gene geneRecord
		if err := json.NewDecoder(resp.Body).Decode(&gene); err != nil {
			return geneRecord{}, fmt.Errorf("decode gene response for %s: %w", description, err)
		}
		if gene.ID == "" {
			return geneRecord{}, fmt.Errorf("gene response missing _id for %s", description)
		}

		c.mu.Lock()
		c.geneRecordCache[requestURL] = gene
		c.mu.Unlock()
		writeCachedJSON("gene-records", requestURL, gene)

		return gene, nil
	})
	if err != nil {
		return geneRecord{}, err
	}
	return value.(geneRecord), nil
}

func (c *Client) FetchProteinSequence(ctx context.Context, targetID int, sequenceID string) (model.ProteinSequenceData, error) {
	sequenceID = strings.TrimSpace(sequenceID)
	if sequenceID == "" {
		return model.ProteinSequenceData{}, fmt.Errorf("empty protein sequence id")
	}
	if sequence, err := c.fetchProteinSequenceByTranscript(ctx, sequenceID); err == nil {
		return sequence, nil
	}
	if targetID == 0 {
		return model.ProteinSequenceData{}, fmt.Errorf("no target proteome id available to resolve protein %s", sequenceID)
	}
	gene, err := c.FetchGeneByProtein(ctx, targetID, sequenceID)
	if err != nil {
		return model.ProteinSequenceData{}, err
	}
	return c.fetchProteinSequenceByTranscript(ctx, gene.ID)
}

func (c *Client) FetchNucleotideSequence(ctx context.Context, targetID int, sequenceID string, program string) (model.ProteinSequenceData, error) {
	sequenceID = strings.TrimSpace(sequenceID)
	if sequenceID == "" {
		return model.ProteinSequenceData{}, fmt.Errorf("empty nucleotide sequence id")
	}
	_ = program
	if sequence, err := c.fetchCDSSequenceByTranscript(ctx, sequenceID); err == nil {
		return sequence, nil
	}
	if targetID == 0 {
		return model.ProteinSequenceData{}, fmt.Errorf("no target proteome id available to resolve nucleotide sequence %s", sequenceID)
	}
	gene, err := c.FetchGeneByProtein(ctx, targetID, sequenceID)
	if err != nil {
		if byTranscript, transcriptErr := c.FetchGeneByTranscript(ctx, targetID, sequenceID); transcriptErr == nil {
			gene = byTranscript
		} else {
			return model.ProteinSequenceData{}, err
		}
	}
	transcript, err := gene.PrimaryTranscriptByProtein(sequenceID)
	if err != nil {
		transcript, err = gene.PrimaryTranscript(sequenceID)
	}
	if err != nil {
		transcript, err = gene.PrimaryTranscript("")
	}
	if err != nil {
		return model.ProteinSequenceData{}, err
	}
	return c.fetchCDSSequenceByTranscript(ctx, transcript.SecondaryIdentifier)
}

func (c *Client) FetchProteinQuerySequence(ctx context.Context, species model.SpeciesCandidate, proteinID string) (*model.QuerySequenceSource, error) {
	gene, err := c.FetchGeneByProtein(ctx, species.ProteomeID, proteinID)
	if err != nil {
		return nil, err
	}
	transcript, err := gene.PrimaryTranscriptByProtein(proteinID)
	if err != nil {
		return nil, err
	}
	sequence, err := c.fetchProteinSequenceByTranscript(ctx, transcript.SecondaryIdentifier)
	if err != nil {
		return nil, err
	}
	source := &model.QuerySequenceSource{
		Sequence:          sequence.Sequence,
		SourceDatabase:    c.Name(),
		SourceProteomeID:  species.ProteomeID,
		SourceJBrowseName: species.JBrowseName,
		SourceGenomeLabel: species.GenomeLabel,
		GeneID:            strings.TrimSpace(gene.PrimaryIdentifier),
		TranscriptID:      strings.TrimSpace(transcript.PrimaryIdentifier),
		ProteinID:         strings.TrimSpace(transcript.Protein),
		OrganismShort:     gene.OrganismShortName(),
		Annotation:        gene.AnnotationVersion(),
	}
	applyPhytozomeQueryLabels(source, gene)
	return source, nil
}

func (c *Client) fetchProteinSequenceByTranscript(ctx context.Context, transcriptInternalID string) (model.ProteinSequenceData, error) {
	transcriptInternalID = strings.TrimSpace(transcriptInternalID)
	c.mu.RLock()
	if cached, ok := c.proteinSequenceCache[transcriptInternalID]; ok {
		c.mu.RUnlock()
		return cached, nil
	}
	c.mu.RUnlock()
	if cached, ok := readCachedJSON[model.ProteinSequenceData]("protein-sequences-v2", transcriptInternalID); ok && strings.TrimSpace(cached.Sequence) != "" {
		c.mu.Lock()
		c.proteinSequenceCache[transcriptInternalID] = cached
		c.mu.Unlock()
		return cached, nil
	}
	if cached, ok := readCachedText("protein-sequences", transcriptInternalID); ok && strings.TrimSpace(cached) != "" {
		legacy := model.ProteinSequenceData{Sequence: strings.TrimSpace(cached)}
		c.mu.Lock()
		c.proteinSequenceCache[transcriptInternalID] = legacy
		c.mu.Unlock()
		return legacy, nil
	}

	value, err, _ := c.sf.Do("protein-seq:"+transcriptInternalID, func() (any, error) {
		c.mu.RLock()
		if cached, ok := c.proteinSequenceCache[transcriptInternalID]; ok {
			c.mu.RUnlock()
			return cached, nil
		}
		c.mu.RUnlock()
		if cached, ok := readCachedJSON[model.ProteinSequenceData]("protein-sequences-v2", transcriptInternalID); ok && strings.TrimSpace(cached.Sequence) != "" {
			c.mu.Lock()
			c.proteinSequenceCache[transcriptInternalID] = cached
			c.mu.Unlock()
			return cached, nil
		}
		if cached, ok := readCachedText("protein-sequences", transcriptInternalID); ok && strings.TrimSpace(cached) != "" {
			legacy := model.ProteinSequenceData{Sequence: strings.TrimSpace(cached)}
			c.mu.Lock()
			c.proteinSequenceCache[transcriptInternalID] = legacy
			c.mu.Unlock()
			return legacy, nil
		}

		requestURL := "https://phytozome-next.jgi.doe.gov/api/db/sequence/protein/" + url.PathEscape(transcriptInternalID)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
		if err != nil {
			return model.ProteinSequenceData{}, fmt.Errorf("create protein sequence request: %w", err)
		}

		resp, err := c.baseHTTP.Do(req)
		if err != nil {
			return model.ProteinSequenceData{}, fmt.Errorf("fetch protein sequence: %w", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode == http.StatusNoContent {
			return model.ProteinSequenceData{}, fmt.Errorf("no protein sequence for transcript id %s", transcriptInternalID)
		}
		if resp.StatusCode != http.StatusOK {
			body := readShortErrorBody(resp.Body)
			return model.ProteinSequenceData{}, fmt.Errorf("fetch protein sequence: status %s body %s", resp.Status, strings.TrimSpace(string(body)))
		}

		var payload proteinSequenceResponse
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			return model.ProteinSequenceData{}, fmt.Errorf("decode protein sequence response: %w", err)
		}
		if len(payload) == 0 || strings.TrimSpace(payload[0].Residues) == "" {
			return model.ProteinSequenceData{}, fmt.Errorf("protein sequence response empty for transcript id %s", transcriptInternalID)
		}
		record := model.ProteinSequenceData{
			Sequence:       strings.TrimSpace(payload[0].Residues),
			OriginalHeader: phytozomeProteinOriginalHeader(payload[0]),
		}

		c.mu.Lock()
		c.proteinSequenceCache[transcriptInternalID] = record
		c.mu.Unlock()
		writeCachedJSON("protein-sequences-v2", transcriptInternalID, record)

		return record, nil
	})
	if err != nil {
		return model.ProteinSequenceData{}, err
	}
	return value.(model.ProteinSequenceData), nil
}

func (c *Client) fetchCDSSequenceByTranscript(ctx context.Context, transcriptInternalID string) (model.ProteinSequenceData, error) {
	return c.fetchNucleotideSequenceByTranscript(ctx, "cds", transcriptInternalID)
}

func (c *Client) fetchNucleotideSequenceByTranscript(ctx context.Context, sequenceKind string, transcriptInternalID string) (model.ProteinSequenceData, error) {
	transcriptInternalID = strings.TrimSpace(transcriptInternalID)
	sequenceKind = strings.ToLower(strings.TrimSpace(sequenceKind))
	if sequenceKind == "" {
		sequenceKind = "cds"
	}
	cacheKey := sequenceKind + ":" + transcriptInternalID
	c.mu.RLock()
	if cached, ok := c.proteinSequenceCache[cacheKey]; ok {
		c.mu.RUnlock()
		return cached, nil
	}
	c.mu.RUnlock()
	cacheName := "nucleotide-sequences-v1"
	if cached, ok := readCachedJSON[model.ProteinSequenceData](cacheName, cacheKey); ok && strings.TrimSpace(cached.Sequence) != "" {
		c.mu.Lock()
		c.proteinSequenceCache[cacheKey] = cached
		c.mu.Unlock()
		return cached, nil
	}
	value, err, _ := c.sf.Do("nucleotide-seq:"+cacheKey, func() (any, error) {
		c.mu.RLock()
		if cached, ok := c.proteinSequenceCache[cacheKey]; ok {
			c.mu.RUnlock()
			return cached, nil
		}
		c.mu.RUnlock()
		if cached, ok := readCachedJSON[model.ProteinSequenceData](cacheName, cacheKey); ok && strings.TrimSpace(cached.Sequence) != "" {
			c.mu.Lock()
			c.proteinSequenceCache[cacheKey] = cached
			c.mu.Unlock()
			return cached, nil
		}

		requestURL := "https://phytozome-next.jgi.doe.gov/api/db/sequence/" + url.PathEscape(sequenceKind) + "/" + url.PathEscape(transcriptInternalID)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
		if err != nil {
			return model.ProteinSequenceData{}, fmt.Errorf("create nucleotide sequence request: %w", err)
		}
		resp, err := c.baseHTTP.Do(req)
		if err != nil {
			return model.ProteinSequenceData{}, fmt.Errorf("fetch nucleotide sequence: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusNoContent {
			return model.ProteinSequenceData{}, fmt.Errorf("no nucleotide sequence for transcript id %s", transcriptInternalID)
		}
		if resp.StatusCode != http.StatusOK {
			body := readShortErrorBody(resp.Body)
			return model.ProteinSequenceData{}, fmt.Errorf("fetch nucleotide sequence: status %s body %s", resp.Status, strings.TrimSpace(string(body)))
		}
		var payload proteinSequenceResponse
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			return model.ProteinSequenceData{}, fmt.Errorf("decode nucleotide sequence response: %w", err)
		}
		if len(payload) == 0 || strings.TrimSpace(payload[0].Residues) == "" {
			return model.ProteinSequenceData{}, fmt.Errorf("nucleotide sequence response empty for transcript id %s", transcriptInternalID)
		}
		record := model.ProteinSequenceData{
			Sequence:       strings.TrimSpace(payload[0].Residues),
			OriginalHeader: phytozomeProteinOriginalHeader(payload[0]),
		}
		c.mu.Lock()
		c.proteinSequenceCache[cacheKey] = record
		c.mu.Unlock()
		writeCachedJSON(cacheName, cacheKey, record)
		return record, nil
	})
	if err != nil {
		return model.ProteinSequenceData{}, err
	}
	return value.(model.ProteinSequenceData), nil
}

func phytozomeProteinOriginalHeader(entry struct {
	Uniquename string `json:"uniquename"`
	Name       string `json:"name"`
	Organism   string `json:"organism"`
	GenomeID   string `json:"phytozome_genome_id"`
	Residues   string `json:"residues"`
}) string {
	parts := make([]string, 0, 2)
	if organism := strings.TrimSpace(entry.Organism); organism != "" {
		parts = append(parts, organism)
	}
	if id := strings.TrimSpace(firstNonEmpty(entry.Name, entry.Uniquename)); id != "" {
		parts = append(parts, id)
	}
	if len(parts) == 0 {
		return ""
	}
	return ">" + strings.Join(parts, "|")
}

func (c *Client) FetchGeneQuerySequence(ctx context.Context, species model.SpeciesCandidate, reportType string, identifier string) (*model.QuerySequenceSource, error) {
	var gene model.QuerySequenceSource
	gene.SourceDatabase = c.Name()
	gene.SourceProteomeID = species.ProteomeID
	gene.SourceJBrowseName = species.JBrowseName
	gene.SourceGenomeLabel = species.GenomeLabel

	switch reportType {
	case "gene":
		rawGene, err := c.FetchGeneByGeneID(ctx, species.ProteomeID, identifier)
		if err != nil {
			return nil, err
		}
		applyPhytozomeQueryLabels(&gene, rawGene)
		gene.GeneID = rawGene.PrimaryIdentifier
		transcript, err := rawGene.PrimaryTranscript("")
		if err != nil {
			return nil, err
		}
		sequence, err := c.fetchProteinSequenceByTranscript(ctx, transcript.SecondaryIdentifier)
		if err != nil {
			return nil, err
		}
		gene.Sequence = sequence.Sequence
		gene.TranscriptID = transcript.PrimaryIdentifier
		gene.ProteinID = transcript.Protein
		gene.OrganismShort = rawGene.OrganismShortName()
		gene.Annotation = rawGene.AnnotationVersion()
	case "transcript":
		rawGene, err := c.FetchGeneByTranscript(ctx, species.ProteomeID, identifier)
		if err != nil {
			return nil, err
		}
		applyPhytozomeQueryLabels(&gene, rawGene)
		gene.GeneID = rawGene.PrimaryIdentifier
		transcript, err := rawGene.PrimaryTranscript(identifier)
		if err != nil {
			return nil, err
		}
		sequence, err := c.fetchProteinSequenceByTranscript(ctx, transcript.SecondaryIdentifier)
		if err != nil {
			return nil, err
		}
		gene.Sequence = sequence.Sequence
		gene.TranscriptID = transcript.PrimaryIdentifier
		gene.ProteinID = transcript.Protein
		gene.OrganismShort = rawGene.OrganismShortName()
		gene.Annotation = rawGene.AnnotationVersion()
	default:
		return nil, fmt.Errorf("unsupported report URL type %q", reportType)
	}
	if gene.GeneID == "" {
		gene.GeneID = identifier
	}

	return &gene, nil
}

func applyPhytozomeQueryLabels(source *model.QuerySequenceSource, gene geneRecord) {
	source.Symbols = strings.Join(dedupePreserveOrder(phytozomekeyword.CopyStringSlice(gene.Symbols)), "; ")
	source.Synonyms = strings.Join(dedupePreserveOrder(phytozomekeyword.CopyStringSlice(gene.Synonyms)), "; ")
	source.AutoDefine = strings.TrimSpace(gene.AutoDefline)
}

func (c *Client) SearchGenesByKeyword(ctx context.Context, proteomeID int, keyword string, limit int) ([]geneRecord, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}

	body, err := json.Marshal(map[string]any{
		"size": limit,
		"query": map[string]any{
			"bool": map[string]any{
				"must": []any{
					map[string]any{
						"query_string": map[string]any{
							"query":            keyword,
							"default_operator": "AND",
							"fields": []string{
								"primaryidentifier^5",
								"transcripts.primaryidentifier^5",
								"transcripts.protein^4",
								"symbols^4",
								"synonyms^3",
								"deflines^2",
								"auto_defline^2",
								"comments",
							},
						},
					},
				},
				"filter": []any{
					map[string]any{
						"term": map[string]any{
							"organism.proteome": proteomeID,
						},
					},
				},
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("encode keyword search body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://phytozome-next.jgi.doe.gov/api/essearch/gene/_search/", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create keyword search request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.baseHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("search genes by keyword: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		payload := readShortErrorBody(resp.Body)
		return nil, fmt.Errorf("keyword search: status %s body %s", resp.Status, strings.TrimSpace(string(payload)))
	}

	var payload esSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode keyword search response: %w", err)
	}

	results := make([]geneRecord, 0, len(payload.Hits.Hits))
	for _, hit := range payload.Hits.Hits {
		if strings.TrimSpace(hit.Source.PrimaryIdentifier) == "" {
			continue
		}
		results = append(results, hit.Source)
	}
	return results, nil
}

func (c *Client) SearchGenesByKeywordBroad(ctx context.Context, proteomeID int, keyword string, limit int) ([]geneRecord, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10000
	}

	bodies := phytozomeKeywordSearchBodies(keyword, proteomeID, limit)
	firstBody := bodies.narrow
	if bodies.plusQualified {
		firstBody = bodies.plusDummy
	}
	searchOrder := []struct {
		name string
		body map[string]any
	}{
		{name: "narrow", body: firstBody},
		{name: "phrase", body: bodies.phrase},
		{name: "broad", body: bodies.broad},
	}

	var last []geneRecord
	for i, search := range searchOrder {
		matches, err := c.searchGenesWithBody(ctx, search.body)
		if err != nil {
			return nil, err
		}
		last = matches
		if i == 0 && len(matches) > 0 {
			return matches, nil
		}
		if search.name == "phrase" && bodies.multiWord && len(matches) > 0 {
			return matches, nil
		}
	}
	return last, nil
}

type keywordSearchBodies struct {
	narrow        map[string]any
	plusDummy     map[string]any
	phrase        map[string]any
	broad         map[string]any
	plusQualified bool
	multiWord     bool
}

func phytozomeKeywordSearchBodies(keyword string, proteomeID int, limit int) keywordSearchBodies {
	terms := phytozomeKeywordTerms(keyword)
	plusQualified := phytozomeKeywordHasPlusQualifier(keyword)
	proteomeFilters := []any{map[string]any{"term": map[string]any{"organism.proteome": proteomeID}}}
	wildcardTerms := make([]any, 0, len(terms))
	for _, term := range terms {
		if plusQualified {
			wildcardTerms = append(wildcardTerms, map[string]any{"match": map[string]any{"custom_all": term}})
			continue
		}
		wildcardTerms = append(wildcardTerms, []any{
			map[string]any{"wildcard": map[string]any{"custom_all": term + "*"}},
			map[string]any{"wildcard": map[string]any{"primaryidentifier": term + "*"}},
		})
	}

	return keywordSearchBodies{
		plusDummy: map[string]any{
			"size":  max(1, limit/2),
			"query": map[string]any{"bool": map[string]any{"must": map[string]any{"match": map[string]any{"organism.proteome": -1}}}},
		},
		narrow: map[string]any{
			"size": limit,
			"query": map[string]any{
				"bool": map[string]any{
					"must": []any{
						map[string]any{
							"query_string": map[string]any{
								"query":            keyword,
								"default_operator": "AND",
								"fields": []string{
									"primaryidentifier^5",
									"transcripts.primaryidentifier^5",
									"transcripts.protein^4",
									"symbols^4",
									"synonyms^3",
									"deflines^2",
									"auto_defline^2",
									"comments",
								},
							},
						},
					},
					"filter": proteomeFilters,
				},
			},
		},
		phrase: map[string]any{
			"size": limit,
			"query": map[string]any{
				"bool": map[string]any{
					"must": []any{
						map[string]any{"match_phrase": map[string]any{"custom_all": strings.ToLower(strings.TrimSpace(keyword))}},
					},
					"filter": proteomeFilters,
				},
			},
		},
		broad: map[string]any{
			"size": limit,
			"query": map[string]any{
				"bool": map[string]any{
					"must": []any{
						map[string]any{"bool": keywordBroadMustClause(plusQualified, wildcardTerms)},
					},
					"filter": proteomeFilters,
				},
			},
		},
		plusQualified: plusQualified,
		multiWord:     len(terms) > 1,
	}
}

func keywordBroadMustClause(plusQualified bool, wildcardTerms []any) map[string]any {
	if plusQualified {
		return map[string]any{"must": wildcardTerms}
	}
	flattened := make([]any, 0, len(wildcardTerms)*2)
	for _, term := range wildcardTerms {
		if group, ok := term.([]any); ok {
			flattened = append(flattened, group...)
			continue
		}
		flattened = append(flattened, term)
	}
	return map[string]any{"should": flattened, "minimum_should_match": 1}
}

func phytozomeKeywordHasPlusQualifier(keyword string) bool {
	keyword = strings.ToLower(strings.TrimSpace(keyword))
	return strings.HasPrefix(keyword, "+") || keywordPlusQualifierPattern.MatchString(keyword)
}

func phytozomeKeywordTerms(keyword string) []string {
	keyword = strings.ToLower(strings.TrimSpace(keyword))
	keyword = strings.TrimLeft(keyword, "+")
	keyword = keywordPlusQualifierPattern.ReplaceAllString(keyword, " ")
	keyword = keywordWhitespacePattern.ReplaceAllString(keyword, " ")
	if keyword == "" {
		return nil
	}
	return strings.Split(keyword, " ")
}

func (c *Client) searchGenesWithBody(ctx context.Context, body map[string]any) ([]geneRecord, error) {
	payloadBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode keyword search body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://phytozome-next.jgi.doe.gov/api/essearch/gene/_search/", bytes.NewReader(payloadBytes))
	if err != nil {
		return nil, fmt.Errorf("create keyword search request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.baseHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("search genes by keyword: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		payload := readShortErrorBody(resp.Body)
		return nil, fmt.Errorf("keyword search: status %s body %s", resp.Status, strings.TrimSpace(string(payload)))
	}

	var payload esSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode keyword search response: %w", err)
	}

	results := make([]geneRecord, 0, len(payload.Hits.Hits))
	for _, hit := range payload.Hits.Hits {
		if strings.TrimSpace(hit.Source.PrimaryIdentifier) == "" {
			continue
		}
		results = append(results, hit.Source)
	}
	return results, nil
}

func (c *Client) SearchKeywordRows(ctx context.Context, species model.SpeciesCandidate, keyword string) ([]model.KeywordResultRow, error) {
	if c.keywordEngine == nil {
		c.keywordEngine = phytozomekeyword.New(c)
	}
	return c.keywordEngine.SearchKeywordRows(ctx, species, keyword)
}

func (c *Client) SearchKeywordRowsWide(ctx context.Context, species model.SpeciesCandidate, keyword string) ([]model.KeywordResultRow, error) {
	if c.keywordEngine == nil {
		c.keywordEngine = phytozomekeyword.New(c)
	}
	return c.keywordEngine.SearchKeywordRowsWide(ctx, species, keyword)
}

func (c *Client) SearchKeywordRowsBroad(ctx context.Context, species model.SpeciesCandidate, keyword string) ([]model.KeywordResultRow, error) {
	return c.SearchKeywordRowsWide(ctx, species, keyword)
}

func looksLikeSpecificGeneIdentifier(value string) bool {
	return phytozomekeyword.LooksLikeSpecificGeneIdentifier(value)
}

func phytozomeGeneReportKeyword(value string) (reportType string, identifier string, ok bool) {
	return phytozomekeyword.PhytozomeGeneReportKeyword(value)
}

func specificIdentifierVariants(value string) []string {
	return phytozomekeyword.SpecificIdentifierVariants(value)
}

func dedupePreserveOrder(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, value)
	}
	return result
}

func copyStringSlice(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	result := make([]string, len(values))
	copy(result, values)
	return result
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}
