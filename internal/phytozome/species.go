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
	"fmt"
	"html"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/KiriKirby/phytozome-go/internal/jsoncompat"
	"github.com/KiriKirby/phytozome-go/internal/model"
	phygoboost "github.com/KiriKirby/phytozome-go/internal/phygoboost"
	"github.com/KiriKirby/phytozome-go/internal/searchengine/phytozomekeyword"
	"golang.org/x/sync/singleflight"
)

const projectOverviewURL = "https://phytozome-next.jgi.doe.gov/api/content/project/phytozome"
const homePageURL = "https://phytozome-next.jgi.doe.gov/"

var (
	rowPattern          = regexp.MustCompile(`(?is)<tr>\s*<td><a href="/info/([^"]+)">(.+?)</a></td>\s*<td>(.*?)</td>\s*<td[^>]*>(.*?)</td>\s*</tr>`)
	tagPattern          = regexp.MustCompile(`(?is)<[^>]+>`)
	spacePattern        = regexp.MustCompile(`\s+`)
	searchNoisePattern  = regexp.MustCompile(`[^a-z0-9]+`)
	scriptSrcPattern    = regexp.MustCompile(`(?is)<script[^>]+src="([^"]+\.js)"`)
	targetRecordPattern = regexp.MustCompile(`\{"attributes":\{.*?\},"name":".*?","proteomeId":\d+,"taxId":".*?"\}`)
	// The outage/download page is deliberately parsed as an embedded-data
	// document rather than as one exact HTML template.  Phytozome has changed
	// this page several times already; these expressions accept ordinary
	// declarations, window properties, and descriptive variable names while
	// the JSON decoder below remains the authority for the actual catalogue.
	downloadBasePattern = regexp.MustCompile(`(?is)(?:\b(?:var|let|const)\s+|\bwindow\s*\.\s*)[A-Z0-9_]*(?:BASE|BUNDLE)[A-Z0-9_]*\s*=\s*("(?:\\.|[^"\\])*")`)
	downloadURLPattern  = regexp.MustCompile(`(?is)"(https?://[^"\\]*(?:phytozome[_-]?bundle|phytozome)[^"\\]*)"`)
	downloadDataPattern = regexp.MustCompile(`(?is)(?:\b(?:var|let|const)\s+|\bwindow\s*\.\s*)[A-Z0-9_]*(?:DATA|CATALOG|ORGANISM|GENOME)[A-Z0-9_]*\s*=`)
	downloadHrefPattern = regexp.MustCompile(`(?is)href\s*=\s*"([^"]+)"`)
)

type projectSection struct {
	TypeName string `json:"typeName"`
	HTML     string `json:"html"`
}

type Client struct {
	baseHTTP *http.Client

	mu                     sync.RWMutex
	speciesCandidatesCache []model.SpeciesCandidate
	targetRecordsCache     map[string]targetRecord
	geneRecordCache        map[string]geneRecord
	proteinSequenceCache   map[string]model.ProteinSequenceData
	localBlastResults      map[string]model.BlastResult
	keywordEngine          *phytozomekeyword.Engine
	sf                     singleflight.Group
}

func NewClient(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = defaultHTTPClient()
	}
	client := &Client{
		baseHTTP:             httpClient,
		geneRecordCache:      make(map[string]geneRecord),
		proteinSequenceCache: make(map[string]model.ProteinSequenceData),
		localBlastResults:    make(map[string]model.BlastResult),
		targetRecordsCache:   make(map[string]targetRecord),
	}
	client.keywordEngine = phytozomekeyword.New(client)
	return client
}

func (c *Client) Name() string {
	return "Phytozome"
}

func (c *Client) FetchSpeciesCandidates(ctx context.Context) ([]model.SpeciesCandidate, error) {
	return phygoboost.RunTaskSpecValue(ctx, phygoboost.TaskSpec{
		Level:       phygoboost.ExecManaged,
		Domain:      "phytozome-next.jgi.doe.gov",
		Description: "fetch phytozome species candidates",
	}, func(runCtx context.Context) ([]model.SpeciesCandidate, error) {
		c.mu.RLock()
		if len(c.speciesCandidatesCache) > 0 {
			cached := append([]model.SpeciesCandidate(nil), c.speciesCandidatesCache...)
			c.mu.RUnlock()
			return cached, nil
		}
		c.mu.RUnlock()

		value, err, _ := c.sf.Do("species-candidates", func() (any, error) {
			c.mu.RLock()
			if len(c.speciesCandidatesCache) > 0 {
				cached := append([]model.SpeciesCandidate(nil), c.speciesCandidatesCache...)
				c.mu.RUnlock()
				return cached, nil
			}
			c.mu.RUnlock()

			type speciesFetchResult struct {
				targets      map[string]targetRecord
				releaseDates map[string]string
			}
			results := make([]speciesFetchResult, 2)
			spec := phygoboost.ParallelSpec{Level: phygoboost.ExecManaged, Domain: "phytozome-next.jgi.doe.gov", Description: "load phytozome species metadata"}
			if err := phygoboost.ParallelForSpec(runCtx, spec, len(results), func(parallelCtx context.Context, index int) error {
				switch index {
				case 0:
					targets, err := c.fetchTargetRecords(parallelCtx)
					results[index].targets = targets
					return err
				default:
					releaseDates, err := c.fetchReleaseDates(parallelCtx)
					// Release dates are presentation-only metadata.  The project
					// overview endpoint currently responds with the HTML application
					// shell, not its former JSON payload; never let that optional
					// request prevent the target-record source from opening species
					// selection.
					if err != nil {
						releaseDates = map[string]string{}
					}
					results[index].releaseDates = releaseDates
					return nil
				}
			}); err != nil {
				return nil, err
			}

			candidates := candidatesFromTargets(results[0].targets, results[1].releaseDates)
			if len(candidates) == 0 {
				return nil, fmt.Errorf("no species candidates found in target records")
			}

			c.mu.Lock()
			c.speciesCandidatesCache = append([]model.SpeciesCandidate(nil), candidates...)
			c.targetRecordsCache = cloneTargetRecords(results[0].targets)
			c.mu.Unlock()

			return append([]model.SpeciesCandidate(nil), candidates...), nil
		})
		if err != nil {
			return nil, err
		}
		return value.([]model.SpeciesCandidate), nil
	})
}

func (c *Client) fetchReleaseDates(ctx context.Context) (map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, projectOverviewURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	resp, err := c.baseHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch project overview: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch project overview: unexpected status %s", resp.Status)
	}

	body, err := readLimited(resp.Body, maxPhytozomeJSONBytes, "project overview response")
	if err != nil {
		return nil, fmt.Errorf("read project overview: %w", err)
	}

	var sections []projectSection
	if err := json.Unmarshal(body, &sections); err != nil {
		// The server may return the public HTML page for this legacy API
		// route.  It is still useful when it contains the old overview table,
		// but it is never a reason to fail species discovery.
		if strings.HasPrefix(strings.TrimSpace(string(body)), "<") {
			return parseReleaseDates(string(body)), nil
		}
		return nil, fmt.Errorf("decode project overview: %w", err)
	}

	overviewHTML := ""
	for _, section := range sections {
		if section.TypeName == "overview" {
			overviewHTML = section.HTML
			break
		}
	}
	if overviewHTML == "" {
		return map[string]string{}, nil
	}

	return parseReleaseDates(overviewHTML), nil
}

func FilterSpeciesCandidates(candidates []model.SpeciesCandidate, keyword string) []model.SpeciesCandidate {
	keyword = strings.TrimSpace(strings.ToLower(keyword))
	if keyword == "" {
		return append([]model.SpeciesCandidate(nil), candidates...)
	}

	needleLoose := normalizeSearchLoose(keyword)
	needleTight := normalizeSearchTight(keyword)

	type scoredCandidate struct {
		candidate model.SpeciesCandidate
		score     int
	}

	filtered := make([]scoredCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		score, ok := speciesMatchScore(candidate, keyword, needleLoose, needleTight)
		if ok {
			filtered = append(filtered, scoredCandidate{candidate: candidate, score: score})
		}
	}

	sort.SliceStable(filtered, func(i, j int) bool {
		if filtered[i].score != filtered[j].score {
			return filtered[i].score < filtered[j].score
		}
		return strings.ToLower(filtered[i].candidate.DisplayLabel()) < strings.ToLower(filtered[j].candidate.DisplayLabel())
	})

	result := make([]model.SpeciesCandidate, 0, len(filtered))
	for _, item := range filtered {
		result = append(result, item.candidate)
	}
	return result
}

func speciesMatchScore(candidate model.SpeciesCandidate, rawKeyword, looseKeyword, tightKeyword string) (int, bool) {
	searchText := candidate.SearchText()
	if strings.Contains(searchText, rawKeyword) {
		return 0, true
	}

	parts := candidateSearchParts(candidate)
	best := 0
	found := false

	for _, part := range parts {
		loosePart := normalizeSearchLoose(part)
		tightPart := normalizeSearchTight(part)

		switch {
		case looseKeyword != "" && strings.HasPrefix(loosePart, looseKeyword):
			if !found || 1 < best {
				best = 1
			}
			found = true
		case tightKeyword != "" && strings.HasPrefix(tightPart, tightKeyword):
			if !found || 2 < best {
				best = 2
			}
			found = true
		case looseKeyword != "" && strings.Contains(loosePart, looseKeyword):
			if !found || 3 < best {
				best = 3
			}
			found = true
		case tightKeyword != "" && strings.Contains(tightPart, tightKeyword):
			if !found || 4 < best {
				best = 4
			}
			found = true
		}
	}

	return best, found
}

func candidateSearchParts(candidate model.SpeciesCandidate) []string {
	return []string{
		candidate.JBrowseName,
		candidate.GenomeLabel,
		candidate.CommonName,
		candidate.SearchAlias,
	}
}

func normalizeSearchLoose(value string) string {
	value = strings.ToLower(value)
	value = searchNoisePattern.ReplaceAllString(value, " ")
	value = spacePattern.ReplaceAllString(value, " ")
	return strings.TrimSpace(value)
}

func normalizeSearchTight(value string) string {
	return strings.ReplaceAll(normalizeSearchLoose(value), " ", "")
}

func parseSpeciesCandidates(overviewHTML string, targets map[string]targetRecord) []model.SpeciesCandidate {
	return candidatesFromTargets(targets, parseReleaseDates(overviewHTML))
}

func parseReleaseDates(overviewHTML string) map[string]string {
	matches := rowPattern.FindAllStringSubmatch(overviewHTML, -1)
	releaseDates := make(map[string]string, len(matches))

	for _, match := range matches {
		if len(match) < 5 {
			continue
		}
		jbrowseName := cleanText(match[1])
		releaseDate := cleanText(match[4])
		if jbrowseName == "" || releaseDate == "" {
			continue
		}
		releaseDates[jbrowseName] = releaseDate
	}

	return releaseDates
}

func candidatesFromTargets(targets map[string]targetRecord, releaseDates map[string]string) []model.SpeciesCandidate {
	candidates := make([]model.SpeciesCandidate, 0, len(targets))

	for _, target := range targets {
		jbrowseName := cleanText(target.Attributes.JBrowseName)
		if jbrowseName == "" || target.ProteomeID == 0 {
			continue
		}

		searchAlias := strings.TrimSpace(target.Attributes.DisplayName + " " + target.Attributes.DisplayVersion)
		genomeLabel := searchAlias
		if genomeLabel == "" {
			genomeLabel = cleanText(target.Name)
		}

		candidate := model.SpeciesCandidate{
			ProteomeID:  target.ProteomeID,
			JBrowseName: jbrowseName,
			GenomeLabel: genomeLabel,
			CommonName:  cleanText(target.Attributes.CommonName),
			ReleaseDate: cleanText(releaseDates[jbrowseName]),
			SearchAlias: searchAlias,
		}
		if candidate.GenomeLabel == "" {
			continue
		}
		candidates = append(candidates, candidate)
	}

	sort.Slice(candidates, func(i, j int) bool {
		left := strings.ToLower(candidates[i].DisplayLabel())
		right := strings.ToLower(candidates[j].DisplayLabel())
		if left != right {
			return left < right
		}
		return candidates[i].ProteomeID < candidates[j].ProteomeID
	})

	return candidates
}

func cleanText(raw string) string {
	raw = tagPattern.ReplaceAllString(raw, " ")
	raw = html.UnescapeString(raw)
	raw = strings.ReplaceAll(raw, "\u00a0", " ")
	raw = spacePattern.ReplaceAllString(raw, " ")
	return strings.TrimSpace(raw)
}

type targetRecord struct {
	Attributes struct {
		CommonName     string `json:"commonName"`
		DisplayName    string `json:"displayName"`
		DisplayVersion string `json:"displayVersion"`
		JBrowseName    string `json:"jbrowseName"`
	} `json:"attributes"`
	Name         string `json:"name"`
	ProteomeID   int    `json:"proteomeId"`
	TaxID        string `json:"taxId"`
	BundleFolder string `json:"-"`
}

func (t *targetRecord) UnmarshalJSON(data []byte) error {
	type targetRecordWire struct {
		Attributes struct {
			CommonName     string `json:"commonName"`
			DisplayName    string `json:"displayName"`
			DisplayVersion string `json:"displayVersion"`
			JBrowseName    string `json:"jbrowseName"`
			ShortName      string `json:"shortName"`
		} `json:"attributes"`
		Name       string            `json:"name"`
		ProteomeID jsoncompat.Int    `json:"proteomeId"`
		TaxID      jsoncompat.String `json:"taxId"`
	}
	var wire targetRecordWire
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	t.Attributes.CommonName = wire.Attributes.CommonName
	t.Attributes.DisplayName = wire.Attributes.DisplayName
	t.Attributes.DisplayVersion = wire.Attributes.DisplayVersion
	t.Attributes.JBrowseName = wire.Attributes.JBrowseName
	t.Name = wire.Name
	t.ProteomeID = int(wire.ProteomeID)
	t.TaxID = string(wire.TaxID)
	t.BundleFolder = strings.TrimSpace(wire.Attributes.ShortName)
	return nil
}

func cloneTargetRecords(records map[string]targetRecord) map[string]targetRecord {
	if len(records) == 0 {
		return nil
	}
	cloned := make(map[string]targetRecord, len(records))
	for key, record := range records {
		cloned[key] = record
	}
	return cloned
}

func (c *Client) fetchTargetRecords(ctx context.Context) (map[string]targetRecord, error) {
	homePage, err := c.fetchHomePage(ctx)
	if err != nil {
		return nil, err
	}
	// Phytozome's public outage/download page carries the current organism
	// catalogue as an inline JavaScript data table.  Prefer it when present:
	// unlike the retired SPA bundles, it is a first-party, server-rendered
	// contract and each release directory names its real proteome ID.
	if targets, downloadErr := c.fetchTargetRecordsFromDownloadCatalog(ctx, homePage); downloadErr == nil && len(targets) > 0 {
		return targets, nil
	} else if downloadErr != nil {
		downloadErr = fmt.Errorf("outage download catalogue: %w", downloadErr)
		return c.fetchTargetRecordsFromBundlesWithFallback(ctx, homePage, downloadErr)
	}
	return c.fetchTargetRecordsFromBundlesWithFallback(ctx, homePage, nil)
}

func (c *Client) fetchTargetRecordsFromBundlesWithFallback(ctx context.Context, homePage []byte, priorErr error) (map[string]targetRecord, error) {
	scriptURLs, err := extractBundleScriptURLs(homePage)
	if err != nil {
		if priorErr != nil {
			return nil, fmt.Errorf("%v; SPA bundle fallback: %w", priorErr, err)
		}
		return nil, err
	}
	targets, bundleErr := c.fetchTargetRecordsFromBundles(ctx, scriptURLs)
	if bundleErr != nil && priorErr != nil {
		return nil, fmt.Errorf("%v; SPA bundle fallback: %w", priorErr, bundleErr)
	}
	return targets, bundleErr
}

type downloadCatalogEntry struct {
	Name       string
	Assembly   string
	Annotation string
	Folder     string
}

type downloadProteome struct {
	ID         int
	Annotation string
}

func (c *Client) fetchTargetRecordsFromDownloadCatalog(ctx context.Context, page []byte) (map[string]targetRecord, error) {
	baseURL, entries, err := extractDownloadCatalog(page)
	if err != nil {
		return nil, err
	}
	byFolder := make(map[string][]downloadCatalogEntry, len(entries))
	for _, entry := range entries {
		byFolder[entry.Folder] = append(byFolder[entry.Folder], entry)
	}

	type directoryResult struct {
		folder    string
		proteomes []downloadProteome
		err       error
	}
	folders := make([]string, 0, len(byFolder))
	for folder := range byFolder {
		folders = append(folders, folder)
	}
	sort.Strings(folders)
	results := make([]directoryResult, len(folders))
	spec := phygoboost.ParallelSpec{
		Level:       phygoboost.ExecManaged,
		Domain:      "portal.nersc.gov",
		Description: "resolve phytozome download proteome identifiers",
	}
	// The shared resource manager ramps this host up only after successful,
	// low-latency responses and backs off on pressure/rate limits.  This keeps
	// the many independent small directory reads fast without an unbounded
	// remote burst.
	_ = phygoboost.ParallelForSpec(ctx, spec, len(folders), func(parallelCtx context.Context, index int) error {
		folder := folders[index]
		listing, fetchErr := c.fetchDownloadDirectory(parallelCtx, baseURL, folder)
		if fetchErr != nil {
			results[index] = directoryResult{folder: folder, err: fetchErr}
			return nil
		}
		results[index] = directoryResult{folder: folder, proteomes: parseDownloadDirectoryProteomes(folder, listing)}
		return nil
	})

	targets := make(map[string]targetRecord, len(entries))
	for _, result := range results {
		if result.err != nil || len(result.proteomes) == 0 {
			continue
		}
		for _, entry := range byFolder[result.folder] {
			for _, proteome := range matchingDownloadProteomes(entry, result.proteomes) {
				key := fmt.Sprintf("%s_%d_%s", entry.Folder, proteome.ID, normalizeDownloadToken(proteome.Annotation))
				targets[key] = downloadTargetRecord(entry, proteome)
			}
		}
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("download catalogue yielded no resolvable proteome identifiers")
	}
	return targets, nil
}

func extractDownloadCatalog(page []byte) (*url.URL, []downloadCatalogEntry, error) {
	baseMatch := downloadBasePattern.FindSubmatch(page)
	dataAt := downloadDataPattern.FindIndex(page)
	baseText := ""
	if len(baseMatch) >= 2 {
		decoded, err := strconv.Unquote(string(baseMatch[1]))
		if err != nil {
			return nil, nil, fmt.Errorf("decode download base URL: %w", err)
		}
		baseText = decoded
	} else if urlMatch := downloadURLPattern.FindSubmatch(page); len(urlMatch) >= 2 {
		// The fallback expression captures the URL contents, not its quote
		// delimiters, so applying strconv.Unquote here would reject a valid
		// literal as an unterminated Go string.
		baseText = string(urlMatch[1])
	}
	if strings.TrimSpace(baseText) == "" || dataAt == nil {
		return nil, nil, fmt.Errorf("download catalogue is not present in page")
	}
	baseURL, err := url.Parse(strings.TrimSpace(baseText))
	if err != nil || baseURL.Scheme == "" || baseURL.Host == "" {
		return nil, nil, fmt.Errorf("invalid download base URL %q", baseText)
	}
	arrayStart := bytes.IndexByte(page[dataAt[1]:], '[')
	if arrayStart < 0 {
		return nil, nil, fmt.Errorf("download catalogue has no data array")
	}
	arrayStart += dataAt[1]
	arrayEnd, ok := findMatchingJSONArrayEnd(page, arrayStart)
	if !ok {
		return nil, nil, fmt.Errorf("download catalogue data array is incomplete")
	}
	var raw [][]string
	if err := json.Unmarshal(page[arrayStart:arrayEnd+1], &raw); err != nil {
		return nil, nil, fmt.Errorf("decode download catalogue: %w", err)
	}
	entries := make([]downloadCatalogEntry, 0, len(raw))
	for _, record := range raw {
		if len(record) < 4 {
			continue
		}
		entry := downloadCatalogEntry{Name: cleanText(record[0]), Assembly: cleanText(record[1]), Annotation: cleanText(record[2]), Folder: cleanText(record[3])}
		if entry.Name != "" && entry.Annotation != "" && entry.Folder != "" {
			entries = append(entries, entry)
		}
	}
	if len(entries) == 0 {
		return nil, nil, fmt.Errorf("download catalogue contains no valid organisms")
	}
	return baseURL, entries, nil
}

func (c *Client) fetchDownloadDirectory(ctx context.Context, baseURL *url.URL, folder string) ([]byte, error) {
	if baseURL == nil || strings.TrimSpace(folder) == "" {
		return nil, fmt.Errorf("invalid download directory request")
	}
	directoryURL := baseURL.ResolveReference(&url.URL{Path: path.Join(baseURL.Path, folder) + "/"})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, directoryURL.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("create download directory request: %w", err)
	}
	resp, err := c.baseHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch download directory %s: %w", folder, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch download directory %s: unexpected status %s", folder, resp.Status)
	}
	return readLimited(resp.Body, maxPhytozomeHTMLBytes, "download directory response")
}

func parseDownloadDirectoryProteomes(folder string, listing []byte) []downloadProteome {
	prefix := strings.TrimSpace(folder) + "_"
	seen := make(map[string]struct{})
	proteomes := make([]downloadProteome, 0, 4)
	for _, match := range downloadHrefPattern.FindAllSubmatch(listing, -1) {
		if len(match) < 2 {
			continue
		}
		href := html.UnescapeString(string(match[1]))
		parsed, err := url.Parse(href)
		if err != nil {
			continue
		}
		name := path.Base(parsed.Path)
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		lowerName := strings.ToLower(name)
		suffix := ""
		for _, candidate := range []string{".gene.gff3.gz", ".protein_primarytranscriptonly.fa.gz", ".protein.fa.gz"} {
			if strings.HasSuffix(lowerName, candidate) {
				suffix = candidate
				break
			}
		}
		if suffix == "" {
			continue
		}
		body := name[len(prefix) : len(name)-len(suffix)]
		separator := strings.IndexByte(body, '_')
		if separator <= 0 || separator >= len(body)-1 {
			continue
		}
		id, err := ParseProteomeID(body[:separator])
		if err != nil {
			continue
		}
		annotation := cleanText(body[separator+1:])
		key := strconv.Itoa(id) + "|" + normalizeDownloadToken(annotation)
		if annotation == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		proteomes = append(proteomes, downloadProteome{ID: id, Annotation: annotation})
	}
	return proteomes
}

func matchingDownloadProteomes(entry downloadCatalogEntry, proteomes []downloadProteome) []downloadProteome {
	want := normalizeDownloadToken(entry.Annotation)
	out := make([]downloadProteome, 0, 1)
	for _, proteome := range proteomes {
		if normalizeDownloadToken(proteome.Annotation) == want {
			out = append(out, proteome)
		}
	}
	return out
}

func normalizeDownloadToken(value string) string {
	return strings.ReplaceAll(normalizeSearchLoose(value), " ", "")
}

func downloadTargetRecord(entry downloadCatalogEntry, proteome downloadProteome) targetRecord {
	var record targetRecord
	record.Name = entry.Name
	record.ProteomeID = proteome.ID
	record.Attributes.JBrowseName = fmt.Sprintf("%s_%d", entry.Folder, proteome.ID)
	record.BundleFolder = entry.Folder
	record.Attributes.DisplayName = entry.Name
	record.Attributes.DisplayVersion = entry.Annotation
	return record
}

func findMatchingJSONArrayEnd(value []byte, start int) (int, bool) {
	depth := 0
	inString := false
	escaped := false
	for index := start; index < len(value); index++ {
		ch := value[index]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inString {
			escaped = true
			continue
		}
		if ch == '"' {
			inString = !inString
			continue
		}
		if inString {
			continue
		}
		switch ch {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return index, true
			}
			if depth < 0 {
				return 0, false
			}
		}
	}
	return 0, false
}

func (c *Client) fetchTargetRecordsFromBundles(ctx context.Context, scriptURLs []string) (map[string]targetRecord, error) {
	if len(scriptURLs) == 0 {
		return nil, fmt.Errorf("did not find target records in any homepage bundle")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	failures := make([]string, 0)
	var failuresMu sync.Mutex
	var foundMu sync.Mutex
	var found map[string]targetRecord
	spec := phygoboost.ParallelSpec{Level: phygoboost.ExecManaged, Domain: "phytozome-next.jgi.doe.gov", Description: "scan phytozome homepage bundles"}
	_ = phygoboost.ParallelForSpec(ctx, spec, len(scriptURLs), func(parallelCtx context.Context, index int) error {
		scriptURL := scriptURLs[index]
		bundle, err := c.fetchBundle(parallelCtx, scriptURL)
		if err != nil {
			recordBundleFailure(&failuresMu, &failures, err)
			return nil
		}
		targets, err := extractTargetRecords(bundle)
		if err != nil {
			recordBundleFailure(&failuresMu, &failures, fmt.Errorf("%s: %w", scriptURL, err))
			return nil
		}
		if len(targets) == 0 {
			recordBundleFailure(&failuresMu, &failures, fmt.Errorf("%s: no target records", scriptURL))
			return nil
		}
		foundMu.Lock()
		if found == nil {
			found = targets
			cancel()
		}
		foundMu.Unlock()
		return nil
	})
	if len(found) > 0 {
		return found, nil
	}
	if len(failures) == 0 {
		return nil, fmt.Errorf("did not find target records in any homepage bundle")
	}
	return nil, fmt.Errorf("did not find target records in homepage bundles: %s", strings.Join(failures, "; "))
}

func recordBundleFailure(mu *sync.Mutex, failures *[]string, err error) {
	if err == nil || strings.Contains(err.Error(), context.Canceled.Error()) {
		return
	}
	mu.Lock()
	*failures = append(*failures, err.Error())
	mu.Unlock()
}

func (c *Client) fetchHomePage(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, homePageURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create homepage request: %w", err)
	}

	resp, err := c.baseHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch homepage: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch homepage: unexpected status %s", resp.Status)
	}

	homePage, err := readLimited(resp.Body, maxPhytozomeHTMLBytes, "homepage response")
	if err != nil {
		return nil, fmt.Errorf("read homepage: %w", err)
	}
	return homePage, nil
}

func (c *Client) fetchBundle(ctx context.Context, scriptURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, scriptURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create main bundle request: %w", err)
	}

	resp, err := c.baseHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch bundle %s: %w", scriptURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch bundle %s: unexpected status %s", scriptURL, resp.Status)
	}

	bundle, err := readLimited(resp.Body, maxPhytozomeBundleSize, "bundle response")
	if err != nil {
		return nil, fmt.Errorf("read bundle %s: %w", scriptURL, err)
	}
	return bundle, nil
}

func extractBundleScriptURLs(homePage []byte) ([]string, error) {
	matches := scriptSrcPattern.FindAllSubmatch(homePage, -1)
	if len(matches) == 0 {
		return nil, fmt.Errorf("could not find any JavaScript bundle paths in homepage")
	}

	seen := make(map[string]struct{}, len(matches))
	urls := make([]string, 0, len(matches))
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		path := strings.TrimSpace(string(match[1]))
		if path == "" || !strings.HasSuffix(path, ".js") {
			continue
		}
		if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
			path = "https://phytozome-next.jgi.doe.gov" + path
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		urls = append(urls, path)
	}
	if len(urls) == 0 {
		return nil, fmt.Errorf("could not build JavaScript bundle URLs from homepage")
	}

	slices.SortStableFunc(urls, compareBundlePriority)
	return urls, nil
}

func compareBundlePriority(a, b string) int {
	aMain := strings.Contains(strings.ToLower(a), "/main-")
	bMain := strings.Contains(strings.ToLower(b), "/main-")
	switch {
	case aMain && !bMain:
		return -1
	case !aMain && bMain:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

func extractTargetRecords(bundle []byte) (map[string]targetRecord, error) {
	targets := decodeTargetRecords(targetRecordPattern.FindAll(bundle, -1))
	if len(targets) > 0 {
		return targets, nil
	}

	targets = decodeTargetRecords(extractJSONObjectCandidates(bundle))
	if len(targets) > 0 {
		return targets, nil
	}

	return nil, fmt.Errorf("no valid target records parsed from bundle")
}

func decodeTargetRecords(chunks [][]byte) map[string]targetRecord {
	targets := make(map[string]targetRecord, len(chunks))
	for _, chunk := range chunks {
		var target targetRecord
		if err := json.Unmarshal(chunk, &target); err != nil {
			continue
		}
		if target.Attributes.JBrowseName == "" || target.ProteomeID == 0 {
			continue
		}
		targets[target.Attributes.JBrowseName] = target
	}
	return targets
}

func extractJSONObjectCandidates(bundle []byte) [][]byte {
	results := make([][]byte, 0, 64)
	for i := 0; i < len(bundle); i++ {
		if bundle[i] != '{' {
			continue
		}
		end, ok := findMatchingJSONObjectEnd(bundle, i)
		if !ok {
			continue
		}
		candidate := bundle[i : end+1]
		if !bytes.Contains(candidate, []byte(`"proteomeId"`)) || !bytes.Contains(candidate, []byte(`"jbrowseName"`)) {
			continue
		}
		results = append(results, candidate)
		i = end
	}
	return results
}

func findMatchingJSONObjectEnd(bundle []byte, start int) (int, bool) {
	depth := 0
	inString := false
	escaped := false

	for i := start; i < len(bundle); i++ {
		ch := bundle[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inString {
			escaped = true
			continue
		}
		if ch == '"' {
			inString = !inString
			continue
		}
		if inString {
			continue
		}
		switch ch {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i, true
			}
			if depth < 0 {
				return 0, false
			}
		}
	}
	return 0, false
}

func ParseProteomeID(value string) (int, error) {
	id, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, fmt.Errorf("parse proteome id: %w", err)
	}
	if id <= 0 {
		return 0, fmt.Errorf("parse proteome id: invalid id %d", id)
	}
	return id, nil
}
