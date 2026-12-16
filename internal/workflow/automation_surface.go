// The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0);
// you may not use this file except in compliance with the License. You may obtain a copy of the License at
// https://opensource.org/license/CPAL-1.0.

package workflow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/KiriKirby/phytozome-go/internal/blastplus"
	"github.com/KiriKirby/phytozome-go/internal/cyp"
	"github.com/KiriKirby/phytozome-go/internal/labelname"
	"github.com/KiriKirby/phytozome-go/internal/model"
	"github.com/KiriKirby/phytozome-go/internal/ncbi"
	"github.com/KiriKirby/phytozome-go/internal/sessionsnapshot"
	"github.com/KiriKirby/phytozome-go/internal/source"
)

type AutomationSourceCapability struct {
	ID              string   `json:"id"`
	Keyword         bool     `json:"keyword"`
	Blast           bool     `json:"blast"`
	SpeciesCatalog  bool     `json:"species_catalog"`
	SequenceResolve bool     `json:"sequence_resolve"`
	BlastPrograms   []string `json:"blast_programs,omitempty"`
}

type AutomationNCBISearchType struct {
	ID              string `json:"id"`
	EntrezDB        string `json:"entrez_db"`
	Label           string `json:"label"`
	Description     string `json:"description"`
	ResultDomain    string `json:"result_domain"`
	RecordType      string `json:"record_type"`
	ShowsSymbolName bool   `json:"shows_symbol_name"`
	ShowsGeneLocus  bool   `json:"shows_gene_locus"`
	SupportsWide    bool   `json:"supports_wide"`
}

type AutomationBLASTProgram struct {
	ID                string `json:"id"`
	QueryKind         string `json:"query_kind"`
	TargetKind        string `json:"target_kind"`
	DefaultEValue     string `json:"default_e_value"`
	DefaultMatrix     string `json:"default_matrix"`
	DefaultWordLength string `json:"default_word_length"`
}

type AutomationSurface struct {
	Sources                 []AutomationSourceCapability `json:"sources"`
	NCBISearchTypes         []AutomationNCBISearchType   `json:"ncbi_search_types"`
	BlastPrograms           []string                     `json:"blast_programs"`
	BLASTProgramSettings    []AutomationBLASTProgram     `json:"blast_program_settings"`
	KeywordFallback         []string                     `json:"keyword_fallback_strategies"`
	FASTAHeaderModes        []model.FastaHeaderMode      `json:"fasta_header_modes"`
	FamilyRanking           []model.FamilyRankingColumn  `json:"family_ranking_columns"`
	ExternalReferences      []string                     `json:"external_reference_options"`
	ExportFormats           []string                     `json:"export_formats"`
	MaintenanceComponents   []string                     `json:"maintenance_components"`
	NonInteractivePolicy    string                       `json:"non_interactive_policy"`
	ExcludedSurfaces        []string                     `json:"excluded_surfaces"`
	UnavailablePlaceholders []string                     `json:"unavailable_placeholders"`
}

func AutomationSurfaceDescription() AutomationSurface {
	ncbiTypes := ncbi.SearchableSearchTypes()
	searchTypes := make([]AutomationNCBISearchType, len(ncbiTypes))
	for i, spec := range ncbiTypes {
		searchTypes[i] = AutomationNCBISearchType{
			ID: spec.ID, EntrezDB: spec.EntrezDB, Label: spec.Label, Description: spec.Description,
			ResultDomain: spec.ResultDomain, RecordType: spec.RecordType, ShowsSymbolName: spec.ShowsSymbolName,
			ShowsGeneLocus: spec.ShowsGeneLocus, SupportsWide: spec.SupportsWide,
		}
	}
	programs := []string{"blastn", "blastx", "tblastn", "blastp"}
	return AutomationSurface{
		Sources: []AutomationSourceCapability{
			{ID: "phytozome", Keyword: true, Blast: true, SpeciesCatalog: true, SequenceResolve: true, BlastPrograms: programs},
			{ID: "lemna", Keyword: true, Blast: true, SpeciesCatalog: true, SequenceResolve: true, BlastPrograms: programs},
			{ID: "cyp", Keyword: true, SpeciesCatalog: true, SequenceResolve: true},
			{ID: "tair", Keyword: true, Blast: true, SpeciesCatalog: true, SequenceResolve: true, BlastPrograms: programs},
			{ID: "ncbi", Keyword: true, SpeciesCatalog: true, SequenceResolve: true},
		},
		NCBISearchTypes: searchTypes, BlastPrograms: programs,
		BLASTProgramSettings: []AutomationBLASTProgram{
			{ID: "blastn", QueryKind: "nucleotide", TargetKind: "nucleotide", DefaultEValue: "0.1", DefaultMatrix: "nucleotide-default", DefaultWordLength: "7"},
			{ID: "blastx", QueryKind: "translated-nucleotide", TargetKind: "protein", DefaultEValue: "0.1", DefaultMatrix: "BLOSUM62", DefaultWordLength: "program-default"},
			{ID: "tblastn", QueryKind: "protein", TargetKind: "translated-nucleotide", DefaultEValue: "0.1", DefaultMatrix: "BLOSUM62", DefaultWordLength: "program-default"},
			{ID: "blastp", QueryKind: "protein", TargetKind: "protein", DefaultEValue: "0.1", DefaultMatrix: "BLOSUM62", DefaultWordLength: "program-default"},
		},
		KeywordFallback:         []string{"normal", "wide", "broad"},
		FASTAHeaderModes:        []model.FastaHeaderMode{model.FastaHeaderModePhgo, model.FastaHeaderModePhgoLite, model.FastaHeaderModeOriginal, model.FastaHeaderModeMinimal, model.FastaHeaderModeDisplayName},
		FamilyRanking:           model.FamilyRankingColumns(),
		ExternalReferences:      []string{"auto_label_blast_hits", "uniprot", "interpro", "motif_checker"},
		ExportFormats:           []string{"xlsx", "fasta", "raw_xlsx", "raw_fasta", "pgo_session"},
		MaintenanceComponents:   []string{"blastplus", "cyp", "symbolname"},
		NonInteractivePolicy:    "Missing choices are resolved with documented defaults; no terminal prompt or TUI modal is opened.",
		ExcludedSurfaces:        []string{"canvas", "phylogenetic_tree", "multiple_sequence_alignment"},
		UnavailablePlaceholders: []string{"tair_family_pathway_search", "universal_filter", "legacy_filter", "pdf_data_analysis_report"},
	}
}

type AutomationSequenceResolveRequest struct {
	Source AutomationSourceSelector `json:"source"`
	Input  string                   `json:"input"`
}

type AutomationSequenceResolveResult struct {
	Resolved bool                       `json:"resolved"`
	Source   *model.QuerySequenceSource `json:"source,omitempty"`
}

func (e *AutomationEngine) ResolveSequence(ctx context.Context, request AutomationSequenceResolveRequest) (AutomationSequenceResolveResult, error) {
	if parsed, ok := parseFastaQuerySequenceInput(request.Input); ok {
		return AutomationSequenceResolveResult{Resolved: true, Source: parsed}, nil
	}
	w := e.newWizard()
	src, selected, err := e.resolveSource(ctx, w, request.Source)
	if err != nil {
		return AutomationSequenceResolveResult{}, err
	}
	w.source = src
	var resolved *model.QuerySequenceSource
	var ok bool
	if resolver, implements := src.(source.QueryResolver); implements {
		ok, resolved, err = w.tryResolveSourceQueryInput(ctx, resolver, selected, request.Input)
		if err != nil || ok {
			return AutomationSequenceResolveResult{Resolved: ok, Source: resolved}, err
		}
	}
	if strings.TrimSpace(request.Input) != "" && !strings.Contains(request.Input, "/") && !strings.Contains(request.Input, "\\") {
		if proteinResolver, implements := src.(source.ProteinReportResolver); implements {
			resolved, err = proteinResolver.FetchProteinQuerySequence(ctx, selected, strings.TrimSpace(request.Input))
			if err == nil && resolved != nil {
				return AutomationSequenceResolveResult{Resolved: true, Source: resolved}, nil
			}
			if err != nil {
				return AutomationSequenceResolveResult{}, err
			}
		}
		rows, _, searchErr := searchKeywordRowsForSourceManaged(ctx, src, selected, strings.TrimSpace(request.Input), false, false)
		if searchErr != nil {
			return AutomationSequenceResolveResult{}, searchErr
		}
		if len(rows) > 0 {
			items, resolveErr := w.resolveKeywordRowsToBlastItems(ctx, selected, rows)
			if resolveErr != nil {
				return AutomationSequenceResolveResult{}, resolveErr
			}
			if len(items) > 0 && items[0].QuerySource != nil {
				return AutomationSequenceResolveResult{Resolved: true, Source: items[0].QuerySource}, nil
			}
		}
	}
	if _, looksLikeReportURL := normalizeGeneReportURL(request.Input); looksLikeReportURL {
		candidates, fetchErr := src.FetchSpeciesCandidates(ctx)
		if fetchErr != nil {
			return AutomationSequenceResolveResult{}, fetchErr
		}
		resolved, ok, err = w.resolveQuerySequenceInput(ctx, candidates, request.Input)
	}
	if err != nil {
		return AutomationSequenceResolveResult{}, err
	}
	return AutomationSequenceResolveResult{Resolved: ok, Source: resolved}, nil
}

type AutomationKeywordExportOptions struct {
	Directory       string                `json:"directory"`
	BaseName        string                `json:"base_name,omitempty"`
	SelectedIndexes []int                 `json:"selected_indexes,omitempty"`
	WriteExcel      *bool                 `json:"write_excel,omitempty"`
	WriteFASTA      *bool                 `json:"write_fasta,omitempty"`
	WriteRawExcel   bool                  `json:"write_raw_excel,omitempty"`
	WriteSession    bool                  `json:"write_session,omitempty"`
	FASTAHeaderMode model.FastaHeaderMode `json:"fasta_header_mode,omitempty"`
}

type AutomationKeywordRunRequest struct {
	Source   AutomationSourceSelector       `json:"source"`
	Terms    []AutomationQuery              `json:"terms"`
	Fallback []string                       `json:"fallback,omitempty"`
	Export   AutomationKeywordExportOptions `json:"export"`
}

type AutomationKeywordRunResult struct {
	Source       model.SpeciesCandidate     `json:"source"`
	Rows         []model.KeywordResultRow   `json:"rows"`
	SelectedRows int                        `json:"selected_rows"`
	Attempts     []AutomationKeywordAttempt `json:"attempts"`
	ExcelPath    string                     `json:"excel_path,omitempty"`
	FASTAPath    string                     `json:"fasta_path,omitempty"`
	RawExcelPath string                     `json:"raw_excel_path,omitempty"`
	RawFASTAPath string                     `json:"raw_fasta_path,omitempty"`
	SessionPath  string                     `json:"session_path,omitempty"`
}

func (e *AutomationEngine) RunKeyword(ctx context.Context, request AutomationKeywordRunRequest) (AutomationKeywordRunResult, error) {
	w := e.newWizard()
	src, species, err := e.resolveSource(ctx, w, request.Source)
	if err != nil {
		return AutomationKeywordRunResult{}, err
	}
	w.source = src
	groups := make([]model.KeywordSearchGroup, 0, len(request.Terms))
	allRows := make([]model.KeywordResultRow, 0)
	attempts := make([]AutomationKeywordAttempt, 0)
	for _, query := range request.Terms {
		started := time.Now().UTC()
		rows, current, searchErr := e.searchQueries(ctx, w, species, []AutomationQuery{query}, request.Fallback)
		if searchErr != nil {
			return AutomationKeywordRunResult{}, searchErr
		}
		attempts = append(attempts, current...)
		ended := time.Now().UTC()
		groups = append(groups, model.KeywordSearchGroup{SearchTerm: query.Term, SearchType: "automation", LabelName: query.SymbolName, LabelMethod: "automation request", SearchStartedAt: started, SearchEndedAt: ended, SearchDurationMS: ended.Sub(started).Milliseconds(), Rows: rows})
		allRows = append(allRows, rows...)
	}
	selected, mask, err := selectAutomationKeywordRows(allRows, request.Export.SelectedIndexes)
	if err != nil {
		return AutomationKeywordRunResult{}, err
	}
	outputDir := strings.TrimSpace(request.Export.Directory)
	if outputDir == "" {
		return AutomationKeywordRunResult{}, fmt.Errorf("export.directory is required")
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return AutomationKeywordRunResult{}, err
	}
	baseName := sanitizeExportName(firstNonEmpty(request.Export.BaseName, "keyword"))
	settings := exportSettings{
		BaseName: baseName, OutputDir: outputDir, WriteExcel: boolDefault(request.Export.WriteExcel, true),
		WriteText: boolDefault(request.Export.WriteFASTA, true), WriteRawExcel: request.Export.WriteRawExcel,
		WriteSession: request.Export.WriteSession, FastaHeaderMode: model.NormalizeFastaHeaderMode(request.Export.FASTAHeaderMode, true),
	}
	reportCtx := &keywordReportRunContext{Selected: species, QueryStarted: time.Now().UTC(), SearchEnded: time.Now().UTC(), ReviewStarted: time.Now().UTC(), LabelMode: "automation"}
	if err := w.exportSelectedKeywordFiles(ctx, species, selected, allRows, groups, baseName, outputDir, settings, mask, ModeKeyword, reportCtx, false); err != nil {
		return AutomationKeywordRunResult{}, err
	}
	result := AutomationKeywordRunResult{Source: species, Rows: allRows, SelectedRows: len(selected), Attempts: attempts}
	if settings.WriteExcel {
		result.ExcelPath = filepath.Join(outputDir, baseName+".xlsx")
	}
	if settings.WriteText {
		result.FASTAPath = filepath.Join(outputDir, baseName+".fasta")
	}
	if settings.WriteRawExcel {
		result.RawExcelPath = filepath.Join(outputDir, baseName+"_raw.xlsx")
	}
	if settings.WriteRawExcel && settings.WriteText {
		result.RawFASTAPath = filepath.Join(outputDir, baseName+"_raw.fasta")
	}
	if settings.WriteSession {
		result.SessionPath = sessionsnapshot.DefaultFilePath(outputDir, baseName)
	}
	return result, nil
}

func selectAutomationKeywordRows(rows []model.KeywordResultRow, indexes []int) ([]model.KeywordResultRow, []bool, error) {
	mask := make([]bool, len(rows))
	if len(indexes) == 0 {
		for i := range mask {
			mask[i] = true
		}
		return append([]model.KeywordResultRow(nil), rows...), mask, nil
	}
	selected := make([]model.KeywordResultRow, 0, len(indexes))
	seen := make(map[int]struct{}, len(indexes))
	for _, index := range indexes {
		if index < 0 || index >= len(rows) {
			return nil, nil, fmt.Errorf("selected index %d is outside [0,%d)", index, len(rows))
		}
		if _, ok := seen[index]; ok {
			continue
		}
		seen[index] = struct{}{}
		mask[index] = true
		selected = append(selected, rows[index])
	}
	return selected, mask, nil
}

type AutomationRuntimeStatusRequest struct {
	Components []string `json:"components,omitempty"`
}
type AutomationRuntimeComponent struct {
	Component       string `json:"component"`
	Ready           bool   `json:"ready"`
	Path            string `json:"path,omitempty"`
	UpdateAvailable bool   `json:"update_available,omitempty"`
	Message         string `json:"message,omitempty"`
}
type AutomationRuntimeStatusResult struct {
	Components []AutomationRuntimeComponent `json:"components"`
}
type AutomationRuntimeInstallRequest struct {
	Component string `json:"component"`
	Path      string `json:"path,omitempty"`
}

func (e *AutomationEngine) RuntimeStatus(ctx context.Context, request AutomationRuntimeStatusRequest) AutomationRuntimeStatusResult {
	components := request.Components
	if len(components) == 0 {
		components = []string{"blastplus", "cyp", "symbolname"}
	}
	result := AutomationRuntimeStatusResult{Components: make([]AutomationRuntimeComponent, 0, len(components))}
	for _, name := range components {
		item := AutomationRuntimeComponent{Component: strings.ToLower(strings.TrimSpace(name))}
		switch item.Component {
		case "blastplus":
			item.Ready = blastplus.EnsureToolsOnPath("makeblastdb", "blastn", "blastx", "tblastn", "blastp") == nil
			item.Path, _ = blastplus.ToolsDir()
		case "cyp":
			client := cyp.NewClient(nil)
			item.Path = client.DatabasePath()
			status, err := client.CheckDatabase(ctx)
			if err != nil {
				item.Message = err.Error()
			} else {
				item.Ready = status.Ready
				item.UpdateAvailable = status.UpdateAvailable
			}
		case "symbolname":
			item.Path = labelname.DefaultGeneInfoDatabaseCurrentPath()
			item.Ready = labelname.DefaultGeneInfoDatabaseAvailable()
		default:
			item.Message = "unknown maintenance component"
		}
		result.Components = append(result.Components, item)
	}
	return result
}

func (e *AutomationEngine) InstallRuntime(ctx context.Context, request AutomationRuntimeInstallRequest) (AutomationRuntimeComponent, error) {
	w := e.newWizard()
	name := strings.ToLower(strings.TrimSpace(request.Component))
	e.emit(AutomationEvent{Stage: "runtime", Target: name, Message: "Installing runtime component."})
	switch name {
	case "blastplus":
		path, err := blastplus.InstallManaged(ctx, w.httpClient)
		return AutomationRuntimeComponent{Component: name, Ready: err == nil, Path: path}, err
	case "cyp":
		client := cyp.NewClient(w.httpClient)
		err := client.DownloadDatabase(ctx, func(p cyp.DownloadProgress) {
			e.emit(AutomationEvent{Stage: "runtime", Target: name, Current: int(p.Current), Total: int(p.Total), Message: p.Message})
		})
		return AutomationRuntimeComponent{Component: name, Ready: err == nil, Path: client.DatabasePath()}, err
	case "symbolname":
		path := strings.TrimSpace(request.Path)
		if path == "" {
			path = labelname.DefaultGeneInfoDatabaseCurrentPath()
		}
		err := labelname.EnsureDefaultGeneInfoDatabaseProgress(ctx, path, func(p labelname.GeneInfoProgress) {
			e.emit(AutomationEvent{Stage: "runtime", Target: name, Current: int(p.CurrentBytes), Total: int(p.TotalBytes), Message: p.Message})
		})
		return AutomationRuntimeComponent{Component: name, Ready: err == nil, Path: path}, err
	default:
		return AutomationRuntimeComponent{}, fmt.Errorf("unknown maintenance component %q", request.Component)
	}
}

type AutomationSessionInspectRequest struct {
	Path string `json:"path"`
}
type AutomationSessionInspectResult struct {
	Context             sessionsnapshot.ContextV2                    `json:"context"`
	KeywordRows         int                                          `json:"keyword_rows"`
	BlastRows           int                                          `json:"blast_rows"`
	KeywordSource       *sessionsnapshot.KeywordSourceStateV4        `json:"keyword_source,omitempty"`
	ConfiguredBlast     *model.BlastRequest                          `json:"configured_blast,omitempty"`
	ExportSettings      *sessionsnapshot.ExportSettingsV2            `json:"export_settings,omitempty"`
	ExternalReferences  *sessionsnapshot.ExternalReferenceSettingsV2 `json:"external_references,omitempty"`
	Artifacts           int                                          `json:"artifacts"`
	RuntimeCacheEntries int                                          `json:"runtime_cache_entries"`
	ExcludedSurface     string                                       `json:"excluded_surface,omitempty"`
}

func (e *AutomationEngine) InspectSession(request AutomationSessionInspectRequest) (AutomationSessionInspectResult, error) {
	snapshot, err := sessionsnapshot.ReadFile(strings.TrimSpace(request.Path))
	if err != nil {
		return AutomationSessionInspectResult{}, err
	}
	result := AutomationSessionInspectResult{Context: snapshot.Context, KeywordSource: snapshot.KeywordSource, ExportSettings: snapshot.ExportSettings, ExternalReferences: snapshot.ExternalReferences}
	if snapshot.Keyword != nil {
		for _, group := range snapshot.Keyword.Groups {
			result.KeywordRows += len(group.Rows)
		}
	}
	if snapshot.Blast != nil {
		configured := snapshot.Blast.ConfiguredRequest
		result.ConfiguredBlast = &configured
		for _, run := range snapshot.Blast.Runs {
			result.BlastRows += len(run.Results.Rows)
		}
	}
	if snapshot.Artifacts != nil {
		result.Artifacts = len(snapshot.Artifacts.Entries)
	}
	if snapshot.RuntimeCache != nil {
		result.RuntimeCacheEntries = len(snapshot.RuntimeCache.BlastLabelLookups) + len(snapshot.RuntimeCache.BlastHitLabelLookups) + len(snapshot.RuntimeCache.RowUniProtAccessions) + len(snapshot.RuntimeCache.UniProtLookups) + len(snapshot.RuntimeCache.InterProLookups) + len(snapshot.RuntimeCache.KeywordBlastItems) + len(snapshot.RuntimeCache.QuerySourceResolutions) + len(snapshot.RuntimeCache.KeywordTermRows) + len(snapshot.RuntimeCache.ProteinSequences) + len(snapshot.RuntimeCache.ProteinSequenceMisses) + len(snapshot.RuntimeCache.SpeciesCandidates)
	}
	if snapshot.Canvas != nil || snapshot.CanvasMSA != nil {
		result.ExcludedSurface = "canvas"
	}
	return result, nil
}
