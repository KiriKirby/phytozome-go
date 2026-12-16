// The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0);
// you may not use this file except in compliance with the License. You may obtain a copy of the License at
// https://opensource.org/license/CPAL-1.0. Software distributed under the License is distributed on an "AS IS"
// basis, WITHOUT WARRANTY OF ANY KIND, either express or implied. The Original Code is phytozome GO. The
// Initial Developer is wangsychn. All portions of the code written by wangsychn are Copyright (c) 2026
// wangsychn. All Rights Reserved. Contributor(s): .

package workflow

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KiriKirby/phytozome-go/internal/blastplus"
	"github.com/KiriKirby/phytozome-go/internal/export"
	"github.com/KiriKirby/phytozome-go/internal/model"
	"github.com/KiriKirby/phytozome-go/internal/source"
)

// AutomationEngine is the stable, non-interactive entry point shared by the
// external JSON API and script clients. It deliberately reuses the same
// workflow implementation, caches, schedulers, source adapters, motif matcher,
// family merger, and exporters as the interactive application.
type AutomationEngine struct {
	out               io.Writer
	eventMu           sync.Mutex
	event             func(AutomationEvent)
	blastInstallOnce  sync.Once
	blastInstallError error
}

type AutomationEvent struct {
	Time        time.Time `json:"time"`
	Level       string    `json:"level"`
	Stage       string    `json:"stage"`
	Job         string    `json:"job,omitempty"`
	Target      string    `json:"target,omitempty"`
	Current     int       `json:"current,omitempty"`
	Total       int       `json:"total,omitempty"`
	Message     string    `json:"message"`
	Recoverable bool      `json:"recoverable,omitempty"`
}

type AutomationSourceSelector struct {
	Database   string `json:"database"`
	Species    string `json:"species,omitempty"`
	ProteomeID int    `json:"proteome_id,omitempty"`
	OutputName string `json:"output_name,omitempty"`
}

type AutomationQuery struct {
	Term       string                    `json:"term,omitempty"`
	SymbolName string                    `json:"symbol_name,omitempty"`
	GeneLocus  string                    `json:"gene_locus,omitempty"`
	Aliases    []string                  `json:"aliases,omitempty"`
	Sequence   string                    `json:"sequence,omitempty"`
	Header     string                    `json:"header,omitempty"`
	Source     *AutomationSourceSelector `json:"source,omitempty"`
}

type AutomationKeywordOptions struct {
	Fallback    []string `json:"fallback,omitempty"`
	Deduplicate bool     `json:"deduplicate"`
}

type AutomationBlastOptions struct {
	Program          string `json:"program,omitempty"`
	EValue           string `json:"e_value,omitempty"`
	ComparisonMatrix string `json:"comparison_matrix,omitempty"`
	WordLength       string `json:"word_length,omitempty"`
	AlignmentsToShow int    `json:"alignments_to_show,omitempty"`
	AllowGaps        *bool  `json:"allow_gaps,omitempty"`
	FilterQuery      *bool  `json:"filter_query,omitempty"`
	Execution        string `json:"execution,omitempty"`
}

type AutomationReferenceOptions struct {
	AutoLabelBlastHits   bool  `json:"auto_label_blast_hits,omitempty"`
	UseUniProt           bool  `json:"use_uniprot,omitempty"`
	UseInterPro          bool  `json:"use_interpro,omitempty"`
	CompareInterProQuery *bool `json:"compare_interpro_with_query,omitempty"`
}

type AutomationFamilyOptions struct {
	Enabled                *bool  `json:"enabled,omitempty"`
	MergeAllQueries        *bool  `json:"merge_all_queries,omitempty"`
	MergeRowsByTarget      *bool  `json:"merge_rows_by_target,omitempty"`
	KeepBestHitPerTarget   *bool  `json:"keep_best_hit_per_target,omitempty"`
	PrependOnlyFirstQuery  *bool  `json:"prepend_only_first_query,omitempty"`
	RankingTieBreakerOrder string `json:"ranking_tie_breaker_order,omitempty"`
}

type AutomationExportOptions struct {
	Directory       string                `json:"directory"`
	FASTAHeaderMode model.FastaHeaderMode `json:"fasta_header_mode,omitempty"`
	WriteExcel      *bool                 `json:"write_excel,omitempty"`
	WriteFASTA      *bool                 `json:"write_fasta,omitempty"`
	PrependQueries  bool                  `json:"prepend_queries,omitempty"`
}

type AutomationJobRequest struct {
	Name        string                     `json:"name"`
	QuerySource AutomationSourceSelector   `json:"query_source,omitempty"`
	Queries     []AutomationQuery          `json:"queries"`
	Targets     []AutomationSourceSelector `json:"targets"`
	Keyword     AutomationKeywordOptions   `json:"keyword,omitempty"`
	Blast       AutomationBlastOptions     `json:"blast,omitempty"`
	References  AutomationReferenceOptions `json:"references,omitempty"`
	Motifs      []string                   `json:"motifs,omitempty"`
	Family      AutomationFamilyOptions    `json:"family,omitempty"`
	Export      AutomationExportOptions    `json:"export"`
}

type AutomationBatchRequest struct {
	SchemaVersion   string                 `json:"schema_version,omitempty"`
	ContinueOnError bool                   `json:"continue_on_error,omitempty"`
	Jobs            []AutomationJobRequest `json:"jobs"`
}

type AutomationKeywordAttempt struct {
	Term     string `json:"term"`
	Strategy string `json:"strategy"`
	Rows     int    `json:"rows"`
	Error    string `json:"error,omitempty"`
}

type AutomationTargetResult struct {
	Database       string `json:"database"`
	Species        string `json:"species"`
	ProteomeID     int    `json:"proteome_id"`
	QueryCount     int    `json:"query_count"`
	RawResultCount int    `json:"raw_result_count"`
	ResultCount    int    `json:"result_count"`
	ExcelPath      string `json:"excel_path,omitempty"`
	FASTAPath      string `json:"fasta_path,omitempty"`
	Error          string `json:"error,omitempty"`
}

type AutomationJobResult struct {
	Name            string                     `json:"name"`
	QueryRowCount   int                        `json:"query_row_count"`
	QueryCount      int                        `json:"query_count"`
	KeywordAttempts []AutomationKeywordAttempt `json:"keyword_attempts,omitempty"`
	Targets         []AutomationTargetResult   `json:"targets,omitempty"`
	Error           string                     `json:"error,omitempty"`
}

type AutomationBatchResult struct {
	SchemaVersion string                `json:"schema_version"`
	StartedAt     time.Time             `json:"started_at"`
	FinishedAt    time.Time             `json:"finished_at"`
	Jobs          []AutomationJobResult `json:"jobs"`
	Succeeded     int                   `json:"succeeded"`
	Failed        int                   `json:"failed"`
}

type AutomationSpeciesListRequest struct {
	Database string `json:"database"`
	Search   string `json:"search,omitempty"`
}

type AutomationSpeciesListResult struct {
	Database string                   `json:"database"`
	Species  []model.SpeciesCandidate `json:"species"`
}

type AutomationKeywordSearchRequest struct {
	Source   AutomationSourceSelector `json:"source"`
	Terms    []AutomationQuery        `json:"terms"`
	Fallback []string                 `json:"fallback,omitempty"`
}

type AutomationKeywordSearchResult struct {
	Source   model.SpeciesCandidate     `json:"source"`
	Rows     []model.KeywordResultRow   `json:"rows"`
	Attempts []AutomationKeywordAttempt `json:"attempts"`
}

func NewAutomationEngine(out io.Writer, event func(AutomationEvent)) *AutomationEngine {
	if out == nil {
		out = io.Discard
	}
	return &AutomationEngine{out: out, event: event}
}

func (e *AutomationEngine) emit(event AutomationEvent) {
	e.eventMu.Lock()
	defer e.eventMu.Unlock()
	if event.Time.IsZero() {
		event.Time = time.Now().UTC()
	}
	if event.Level == "" {
		event.Level = "info"
	}
	if e.event != nil {
		e.event(event)
	}
}

func (e *AutomationEngine) newWizard() *BlastWizard {
	w := NewBlastWizard(e.out)
	w.suppressTaskModals = true
	return w
}

func (e *AutomationEngine) ensureBlastPlus(ctx context.Context, w *BlastWizard) error {
	if err := blastplus.EnsureToolsOnPath("makeblastdb", "blastp"); err == nil {
		return nil
	} else if !blastplus.IsMissingToolsError(err) {
		return err
	}
	e.blastInstallOnce.Do(func() {
		e.emit(AutomationEvent{Stage: "runtime", Message: "Installing the managed NCBI BLAST+ tools required by this workflow."})
		_, e.blastInstallError = blastplus.InstallManaged(ctx, w.httpClient)
	})
	if e.blastInstallError != nil {
		return fmt.Errorf("install managed BLAST+: %w", e.blastInstallError)
	}
	return blastplus.EnsureToolsOnPath("makeblastdb", "blastp")
}

func (e *AutomationEngine) ListSpecies(ctx context.Context, request AutomationSpeciesListRequest) (AutomationSpeciesListResult, error) {
	w := e.newWizard()
	src, err := w.dataSourceForDatabase(request.Database)
	if err != nil {
		return AutomationSpeciesListResult{}, err
	}
	candidates, err := src.FetchSpeciesCandidates(ctx)
	if err != nil {
		return AutomationSpeciesListResult{}, err
	}
	search := normalizeAutomationSpeciesKey(request.Search)
	if search != "" {
		filtered := candidates[:0]
		for _, candidate := range candidates {
			if strings.Contains(normalizeAutomationSpeciesKey(automationSpeciesSearchText(candidate)), search) {
				filtered = append(filtered, candidate)
			}
		}
		candidates = filtered
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return strings.ToLower(candidates[i].DisplayLabel()) < strings.ToLower(candidates[j].DisplayLabel())
	})
	return AutomationSpeciesListResult{Database: strings.ToLower(strings.TrimSpace(request.Database)), Species: candidates}, nil
}

func (e *AutomationEngine) SearchKeywords(ctx context.Context, request AutomationKeywordSearchRequest) (AutomationKeywordSearchResult, error) {
	w := e.newWizard()
	src, species, err := e.resolveSource(ctx, w, request.Source)
	if err != nil {
		return AutomationKeywordSearchResult{}, err
	}
	w.source = src
	rows, attempts, err := e.searchQueries(ctx, w, species, request.Terms, request.Fallback)
	return AutomationKeywordSearchResult{Source: species, Rows: rows, Attempts: attempts}, err
}

func (e *AutomationEngine) RunBatch(ctx context.Context, request AutomationBatchRequest) (AutomationBatchResult, error) {
	result := AutomationBatchResult{SchemaVersion: "phgo.external/v1", StartedAt: time.Now().UTC(), Jobs: make([]AutomationJobResult, len(request.Jobs))}
	for index, job := range request.Jobs {
		jobResult, err := e.runJob(ctx, job)
		result.Jobs[index] = jobResult
		if err != nil {
			result.Failed++
			if !request.ContinueOnError {
				result.FinishedAt = time.Now().UTC()
				return result, err
			}
			continue
		}
		result.Succeeded++
	}
	result.FinishedAt = time.Now().UTC()
	return result, nil
}

func (e *AutomationEngine) runJob(ctx context.Context, job AutomationJobRequest) (AutomationJobResult, error) {
	job.Name = strings.TrimSpace(job.Name)
	out := AutomationJobResult{Name: job.Name}
	if job.Name == "" {
		err := fmt.Errorf("job name is required")
		out.Error = err.Error()
		return out, err
	}
	e.emit(AutomationEvent{Stage: "job", Job: job.Name, Message: "Starting job."})

	prepared, attempts, rowCount, err := e.prepareJobQueries(ctx, job)
	out.KeywordAttempts = attempts
	out.QueryRowCount = rowCount
	out.QueryCount = len(prepared)
	if err != nil {
		out.Error = err.Error()
		return out, err
	}
	if len(prepared) == 0 {
		err = fmt.Errorf("job %s produced no BLAST query sequences", job.Name)
		out.Error = err.Error()
		return out, err
	}
	if len(job.Targets) == 0 {
		err = fmt.Errorf("job %s has no targets", job.Name)
		out.Error = err.Error()
		return out, err
	}

	results := make([]AutomationTargetResult, len(job.Targets))
	var wg sync.WaitGroup
	for index := range job.Targets {
		index := index
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[index] = e.runTarget(ctx, job, prepared, job.Targets[index])
		}()
	}
	wg.Wait()
	out.Targets = results
	failed := 0
	for _, target := range results {
		if target.Error != "" {
			failed++
		}
	}
	if failed > 0 {
		err = fmt.Errorf("job %s: %d/%d targets failed", job.Name, failed, len(results))
		out.Error = err.Error()
		return out, err
	}
	e.emit(AutomationEvent{Stage: "job", Job: job.Name, Current: len(results), Total: len(results), Message: "Finished job."})
	return out, nil
}

func (e *AutomationEngine) prepareJobQueries(ctx context.Context, job AutomationJobRequest) ([]blastQueryItem, []AutomationKeywordAttempt, int, error) {
	direct := make([]blastQueryItem, 0, len(job.Queries))
	keywordGroups := make(map[string][]AutomationQuery)
	selectors := make(map[string]AutomationSourceSelector)
	for _, query := range job.Queries {
		if strings.TrimSpace(query.Sequence) == "" {
			selector := job.QuerySource
			if query.Source != nil {
				selector = *query.Source
			}
			key := strings.ToLower(strings.TrimSpace(selector.Database)) + "|" + strconv.Itoa(selector.ProteomeID) + "|" + normalizeAutomationSpeciesKey(selector.Species)
			keywordGroups[key] = append(keywordGroups[key], query)
			selectors[key] = selector
			continue
		}
		header := strings.TrimSpace(query.Header)
		if header == "" {
			header = ">" + firstNonEmpty(strings.TrimSpace(query.SymbolName), strings.TrimSpace(query.Term), "query")
		}
		if !strings.HasPrefix(header, ">") {
			header = ">" + header
		}
		source := &model.QuerySequenceSource{
			Sequence:         normalizeBlastSequence(query.Sequence, model.SequenceProtein),
			ProteinSequence:  normalizeBlastSequence(query.Sequence, model.SequenceProtein),
			SequenceKind:     model.SequenceProtein,
			LabelName:        strings.TrimSpace(query.SymbolName),
			GeneID:           strings.TrimSpace(query.Term),
			OrganismShort:    strings.TrimSpace(job.QuerySource.Species),
			SourceDatabase:   strings.TrimSpace(job.QuerySource.Database),
			SourceProteomeID: job.QuerySource.ProteomeID,
		}
		direct = append(direct, blastQueryItemFromFastaSource(header+"\n"+source.Sequence, source))
	}
	if len(keywordGroups) == 0 {
		return direct, nil, 0, nil
	}
	w := e.newWizard()
	keys := make([]string, 0, len(keywordGroups))
	for key := range keywordGroups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var attempts []AutomationKeywordAttempt
	totalRows := 0
	for _, key := range keys {
		selector := selectors[key]
		src, species, err := e.resolveSource(ctx, w, selector)
		if err != nil {
			return nil, attempts, totalRows, err
		}
		w.source = src
		rows, currentAttempts, err := e.searchQueries(ctx, w, species, keywordGroups[key], job.Keyword.Fallback)
		attempts = append(attempts, currentAttempts...)
		if err != nil {
			return nil, attempts, totalRows + len(rows), err
		}
		rows = deduplicateAutomationKeywordRows(rows)
		totalRows += len(rows)
		items, err := w.resolveKeywordRowsToBlastItems(ctx, species, rows)
		if err != nil {
			return nil, attempts, totalRows, err
		}
		direct = append(direct, items...)
	}
	return direct, attempts, totalRows, nil
}

func (e *AutomationEngine) searchQueries(ctx context.Context, w *BlastWizard, species model.SpeciesCandidate, queries []AutomationQuery, fallback []string) ([]model.KeywordResultRow, []AutomationKeywordAttempt, error) {
	strategies := normalizeAutomationKeywordStrategies(fallback)
	allRows := make([]model.KeywordResultRow, 0, len(queries))
	attempts := make([]AutomationKeywordAttempt, 0, len(queries)*len(strategies))
	for index, query := range queries {
		terms := uniqueAutomationQueryTerms(query)
		if len(terms) == 0 {
			continue
		}
		var found []model.KeywordResultRow
		for _, term := range terms {
			for _, strategy := range strategies {
				wide := strategy == "wide"
				broad := strategy == "broad"
				rows, _, err := searchKeywordRowsForSourceManaged(ctx, w.source, species, term, wide, broad)
				attempt := AutomationKeywordAttempt{Term: term, Strategy: strategy, Rows: len(rows)}
				if err != nil {
					attempt.Error = err.Error()
					attempts = append(attempts, attempt)
					e.emit(AutomationEvent{Level: "warning", Stage: "keyword", Current: index + 1, Total: len(queries), Message: fmt.Sprintf("Keyword %s failed with %s search: %v", term, strategy, err), Recoverable: true})
					continue
				}
				attempts = append(attempts, attempt)
				if len(rows) == 0 {
					continue
				}
				for rowIndex := range rows {
					if symbol := strings.TrimSpace(query.SymbolName); symbol != "" {
						rows[rowIndex].LabelName = symbol
						rows[rowIndex].LabelNameType = "automation request"
					}
				}
				found = rows
				break
			}
			if len(found) > 0 {
				break
			}
		}
		allRows = append(allRows, found...)
		e.emit(AutomationEvent{Stage: "keyword", Current: index + 1, Total: len(queries), Message: fmt.Sprintf("Keyword %s returned %d rows.", strings.Join(terms, " / "), len(found)), Recoverable: len(found) == 0})
	}
	return allRows, attempts, nil
}

func uniqueAutomationQueryTerms(query AutomationQuery) []string {
	values := make([]string, 0, 2+len(query.Aliases))
	seen := make(map[string]struct{}, cap(values))
	for _, raw := range append([]string{query.Term, query.GeneLocus}, query.Aliases...) {
		value := strings.TrimSpace(raw)
		key := strings.ToLower(value)
		if value == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		values = append(values, value)
	}
	return values
}

func (e *AutomationEngine) runTarget(ctx context.Context, job AutomationJobRequest, prepared []blastQueryItem, target AutomationSourceSelector) AutomationTargetResult {
	result := AutomationTargetResult{Database: strings.ToLower(strings.TrimSpace(target.Database)), QueryCount: len(prepared)}
	if result.Database != "phytozome" && result.Database != "lemna" && result.Database != "tair" {
		result.Error = fmt.Sprintf("database %q does not support BLAST; use phytozome, lemna, or tair", target.Database)
		return result
	}
	targetName := firstNonEmpty(strings.TrimSpace(target.OutputName), strings.TrimSpace(target.Species), fmt.Sprintf("proteome-%d", target.ProteomeID))
	e.emit(AutomationEvent{Stage: "blast", Job: job.Name, Target: targetName, Message: "Resolving target species."})
	w := e.newWizard()
	src, species, err := e.resolveSource(ctx, w, target)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	w.source = src
	result.Species = species.DisplayLabel()
	result.ProteomeID = species.ProteomeID

	request := buildBlastRequest(species, prepared[0].Sequence)
	applyAutomationBlastOptions(&request, job.Blast, target.Database)
	if err := e.ensureBlastPlus(ctx, w); err != nil {
		result.Error = err.Error()
		return result
	}
	interProSettings := model.DefaultInterProConservedRegionSettings()
	if job.References.CompareInterProQuery != nil {
		interProSettings.CompareWithQuery = *job.References.CompareInterProQuery
	}
	references := externalReferenceConfig{
		AutoLabelBlastHits: job.References.AutoLabelBlastHits,
		UseUniProt:         job.References.UseUniProt,
		UseInterPro:        job.References.UseInterPro,
		InterProSettings:   interProSettings,
		MotifChecker:       model.MotifCheckerSettings{Enabled: len(job.Motifs) > 0, Motifs: strings.Join(job.Motifs, ",")},
	}
	runs, err := w.executeConfiguredBlastBatchRuns(ctx, cloneBlastQueryItems(prepared), request, references)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	for _, run := range runs {
		result.RawResultCount += len(run.Results.Rows)
	}

	familySettings := automationFamilySettings(job.Family)
	if familySettings.Enabled && len(prepared) > 1 {
		groups := detectFamilyBlastGroups(prepared, familySettings)
		prepared, runs = applyFamilyBlastPlan(prepared, runs, &familyBlastPlan{Settings: familySettings, Groups: groups})
	}
	rows := make([]model.BlastResultRow, 0, result.RawResultCount)
	for _, run := range runs {
		rows = append(rows, run.Results.Rows...)
	}
	result.ResultCount = len(rows)

	outputDir := filepath.Join(job.Export.Directory, sanitizeExportName(job.Name))
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		result.Error = err.Error()
		return result
	}
	baseName := sanitizeExportName(firstNonEmpty(target.OutputName, target.Species, species.SearchAlias, species.GenomeLabel, species.JBrowseName))
	querySources := automationQuerySources(prepared)
	metadata := buildFamilyExportMetadata(querySources)
	if metadata == nil {
		metadata = &model.ExportMetadata{}
	}
	metadata.GeneName = job.Name
	metadata.Motifs = strings.Join(job.Motifs, ",")

	if boolDefault(job.Export.WriteExcel, true) {
		result.ExcelPath = filepath.Join(outputDir, baseName+".xlsx")
		if err := export.WriteBlastResultsExcelWithMetadataManaged(ctx, result.ExcelPath, rows, metadata, nil); err != nil {
			result.Error = err.Error()
			return result
		}
	}
	if boolDefault(job.Export.WriteFASTA, true) {
		result.FASTAPath = filepath.Join(outputDir, baseName+".fasta")
		records, err := w.fetchProteinSequenceRecordsWithProgress(ctx, rows, nil)
		if err != nil {
			result.Error = err.Error()
			return result
		}
		prepended := 0
		if job.Export.PrependQueries {
			records, prepended = prependFamilyQuerySequenceRecords(records, querySources, job.Name, familySettings)
		}
		headerMode := job.Export.FASTAHeaderMode
		if headerMode == "" {
			headerMode = model.FastaHeaderModePhgoLite
		}
		records = applyBlastHeaderMode(records, rows, querySources, prepended, headerMode)
		if err := export.WriteProteinSequencesTextManaged(ctx, result.FASTAPath, records); err != nil {
			result.Error = err.Error()
			return result
		}
	}
	e.emit(AutomationEvent{Stage: "blast", Job: job.Name, Target: targetName, Current: result.ResultCount, Total: result.RawResultCount, Message: "Finished target export."})
	return result
}

func (e *AutomationEngine) resolveSource(ctx context.Context, w *BlastWizard, selector AutomationSourceSelector) (source.DataSource, model.SpeciesCandidate, error) {
	src, err := w.dataSourceForDatabase(selector.Database)
	if err != nil {
		return nil, model.SpeciesCandidate{}, err
	}
	candidates, err := src.FetchSpeciesCandidates(ctx)
	if err != nil {
		return nil, model.SpeciesCandidate{}, err
	}
	species, err := resolveAutomationSpecies(candidates, selector)
	if err != nil {
		return nil, model.SpeciesCandidate{}, fmt.Errorf("%s species %q: %w", selector.Database, selector.Species, err)
	}
	return src, species, nil
}

func resolveAutomationSpecies(candidates []model.SpeciesCandidate, selector AutomationSourceSelector) (model.SpeciesCandidate, error) {
	if selector.ProteomeID != 0 {
		for _, candidate := range candidates {
			if candidate.ProteomeID == selector.ProteomeID {
				return candidate, nil
			}
		}
		return model.SpeciesCandidate{}, fmt.Errorf("proteome id %d was not found", selector.ProteomeID)
	}
	want := normalizeAutomationSpeciesKey(selector.Species)
	if want == "" {
		return model.SpeciesCandidate{}, fmt.Errorf("species or proteome_id is required")
	}
	type scored struct {
		candidate model.SpeciesCandidate
		score     int
	}
	matches := make([]scored, 0, 4)
	for _, candidate := range candidates {
		values := []string{candidate.JBrowseName, candidate.GenomeLabel, candidate.CommonName, candidate.SearchAlias, candidate.LabelName}
		best := 0
		for _, value := range values {
			key := normalizeAutomationSpeciesKey(value)
			switch {
			case key == want:
				best = maxInt(best, 100)
			case strings.HasPrefix(key, want) || strings.HasPrefix(want, key):
				best = maxInt(best, 70)
			case strings.Contains(key, want):
				best = maxInt(best, 40)
			}
		}
		if best > 0 {
			matches = append(matches, scored{candidate: candidate, score: best})
		}
	}
	if len(matches) == 0 {
		return model.SpeciesCandidate{}, fmt.Errorf("no matching species")
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		if matches[i].candidate.IsOfficial != matches[j].candidate.IsOfficial {
			return matches[i].candidate.IsOfficial
		}
		return matches[i].candidate.ProteomeID > matches[j].candidate.ProteomeID
	})
	if len(matches) > 1 && matches[0].score == matches[1].score && matches[0].score < 100 {
		return model.SpeciesCandidate{}, fmt.Errorf("ambiguous selector; use proteome_id (top matches: %s, %s)", matches[0].candidate.DisplayLabel(), matches[1].candidate.DisplayLabel())
	}
	return matches[0].candidate, nil
}

func normalizeAutomationSpeciesKey(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.NewReplacer(" ", "", "_", "", "-", "", ".", "", "(", "", ")", "", "/", "").Replace(value)
}

func automationSpeciesSearchText(candidate model.SpeciesCandidate) string {
	return strings.Join([]string{candidate.JBrowseName, candidate.GenomeLabel, candidate.CommonName, candidate.SearchAlias, candidate.LabelName, fmt.Sprint(candidate.ProteomeID)}, " ")
}

func normalizeAutomationKeywordStrategies(values []string) []string {
	out := []string{"normal"}
	seen := map[string]bool{"normal": true}
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if value != "wide" && value != "broad" && value != "normal" {
			continue
		}
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}

func deduplicateAutomationKeywordRows(rows []model.KeywordResultRow) []model.KeywordResultRow {
	seen := make(map[string]struct{}, len(rows))
	out := make([]model.KeywordResultRow, 0, len(rows))
	for _, row := range rows {
		key := strings.ToLower(strings.Join([]string{row.SourceDatabase, row.SequenceID, row.TranscriptID, row.ProteinID, row.GeneIdentifier}, "|"))
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, row)
	}
	return out
}

func applyAutomationBlastOptions(request *model.BlastRequest, options AutomationBlastOptions, database string) {
	if request == nil {
		return
	}
	request.SequenceKind = model.SequenceProtein
	request.TargetType = "proteome"
	request.Program = strings.ToUpper(strings.TrimPrefix(firstNonEmpty(strings.TrimSpace(options.Program), "BLASTP"), "local:"))
	execution := strings.ToLower(strings.TrimSpace(options.Execution))
	if execution == "local" || (execution == "" && (strings.EqualFold(database, "phytozome") || strings.EqualFold(database, "tair"))) {
		request.Program = "local:" + request.Program
	}
	if execution == "remote" {
		request.Program = strings.TrimPrefix(request.Program, "local:")
	}
	if value := strings.TrimSpace(options.EValue); value != "" {
		request.EValue = value
	}
	if value := strings.TrimSpace(options.ComparisonMatrix); value != "" {
		request.ComparisonMatrix = value
	}
	if value := strings.TrimSpace(options.WordLength); value != "" {
		request.WordLength = value
	}
	if options.AlignmentsToShow > 0 {
		request.AlignmentsToShow = options.AlignmentsToShow
	}
	if options.AllowGaps != nil {
		request.AllowGaps = *options.AllowGaps
	}
	if options.FilterQuery != nil {
		request.FilterQuery = *options.FilterQuery
	}
}

func automationFamilySettings(options AutomationFamilyOptions) model.FamilyBlastSettings {
	settings := model.DefaultFamilyBlastSettings()
	settings.Enabled = boolDefault(options.Enabled, true)
	settings.MergeAllQueries = boolDefault(options.MergeAllQueries, true)
	settings.MergeRowsByTarget = boolDefault(options.MergeRowsByTarget, true)
	settings.KeepBestHitPerTarget = boolDefault(options.KeepBestHitPerTarget, true)
	settings.PrependOnlyFirstQuery = boolDefault(options.PrependOnlyFirstQuery, settings.PrependOnlyFirstQuery)
	if value := strings.TrimSpace(options.RankingTieBreakerOrder); value != "" {
		settings.RankingTieBreakerOrder = value
	}
	return settings
}

func automationQuerySources(items []blastQueryItem) []*model.QuerySequenceSource {
	out := make([]*model.QuerySequenceSource, 0, len(items))
	for _, item := range items {
		if len(item.FamilySources) > 0 {
			out = append(out, item.FamilySources...)
			continue
		}
		if item.QuerySource != nil {
			out = append(out, item.QuerySource)
		}
	}
	return out
}

func boolDefault(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}
