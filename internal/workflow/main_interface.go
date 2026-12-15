// The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0);
// you may not use this file except in compliance with the License. You may obtain a copy of the License at
// https://opensource.org/license/CPAL-1.0. Software distributed under the License is distributed on an "AS IS"
// basis, WITHOUT WARRANTY OF ANY KIND, either express or implied. The Original Code is phytozome GO. The
// Initial Developer is wangsychn. All portions of the code written by wangsychn are Copyright (c) 2026
// wangsychn. All Rights Reserved. Contributor(s): .

package workflow

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/KiriKirby/phytozome-go/internal/cyp"
	"github.com/KiriKirby/phytozome-go/internal/lemna"
	"github.com/KiriKirby/phytozome-go/internal/model"
	"github.com/KiriKirby/phytozome-go/internal/ncbi"
	"github.com/KiriKirby/phytozome-go/internal/phytozome"
	"github.com/KiriKirby/phytozome-go/internal/plaza"
	"github.com/KiriKirby/phytozome-go/internal/prompt"
	"github.com/KiriKirby/phytozome-go/internal/source"
	"github.com/KiriKirby/phytozome-go/internal/tair"
	"github.com/KiriKirby/phytozome-go/internal/tui"
)

type mainInterfaceStateUpdate struct {
	state tui.MainInterfaceState
}

func (e mainInterfaceStateUpdate) Error() string {
	return "main interface state updated"
}

type mainAutoIdentifyChoice string

func hasNonEmptyStrings(values []string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

const (
	mainAutoIdentifyNone  mainAutoIdentifyChoice = ""
	mainAutoIdentifyClose mainAutoIdentifyChoice = "close"
	mainAutoIdentifySkip  mainAutoIdentifyChoice = "skip"
	mainAutoIdentifyAuto  mainAutoIdentifyChoice = "auto"
)

func newMainInterfaceEnabled() bool {
	return true
}

func (w *BlastWizard) runNewMainInterface(ctx context.Context) error {
	state := tui.DefaultMainInterfaceState()
	for {
		result, err := tui.RunMainInterfacePage(tui.MainInterfacePage{
			Info:             w.tuiInfo,
			State:            state,
			SpeciesLoader:    w.mainInterfaceSpeciesOptionsLoader(ctx),
			SpeciesPreflight: w.mainInterfaceSpeciesPreflight(ctx),
		})
		if err != nil {
			return err
		}
		state = tui.NormalizeMainInterfaceState(result.State)
		action := result.Action
	forAction:
		for {
			var actionErr error
			switch action {
			case tui.MainActionExit, "":
				return nil
			case tui.MainActionExploreTool:
				actionErr = w.runMainExploreAction(ctx, state.Explore.Tool)
			case tui.MainActionKeywordSearch, tui.MainActionKeywordWideSearch:
				actionErr = w.runMainKeywordAction(ctx, state, action == tui.MainActionKeywordWideSearch)
			case tui.MainActionBlastRun:
				actionErr = w.runMainBlastAction(ctx, state)
			default:
				actionErr = fmt.Errorf("unsupported main interface action %q", action)
			}
			if actionErr == nil {
				break forAction
			}
			var update mainInterfaceStateUpdate
			if errors.As(actionErr, &update) {
				state = tui.NormalizeMainInterfaceState(update.state)
				break forAction
			}
			if errors.Is(actionErr, prompt.ErrExitRequested) {
				return actionErr
			}
			if isMainInterfaceBack(actionErr) {
				break forAction
			}
			decision, recoveryErr := w.recoverUnexpectedWorkflowError(actionErr, prompt.ErrBackToDatabaseSelection)
			if recoveryErr != nil {
				if errors.Is(recoveryErr, prompt.ErrExitRequested) {
					return recoveryErr
				}
				break forAction
			}
			if decision != recoveryRetry {
				break forAction
			}
		}
	}
}

// mainInterfaceSpeciesPreflight reports CYP installation state and performs a
// confirmed download without creating a nested TUI application. The main page
// owns its confirmation and progress overlays, which keeps mouse and keyboard
// input on one event loop.
func (w *BlastWizard) mainInterfaceSpeciesPreflight(parent context.Context) tui.MainSpeciesPreflight {
	return func(ctx context.Context, request tui.MainSpeciesRequest, download bool, progress func(tui.MainSpeciesPreflightProgress)) (tui.MainSpeciesPreflightStatus, error) {
		if !strings.EqualFold(strings.TrimSpace(request.DatabaseID), "cyp") {
			return tui.MainSpeciesPreflightStatus{Ready: true}, nil
		}
		if parent != nil {
			ctx = mergeContexts(parent, ctx)
		}
		client := cyp.NewClient(w.httpClient)
		status, err := client.CheckDatabase(ctx)
		if err != nil {
			return tui.MainSpeciesPreflightStatus{}, err
		}
		if status.Ready {
			return tui.MainSpeciesPreflightStatus{Ready: true}, nil
		}
		title := "CYP database required"
		message := "The CYP/P450 database is not installed locally. Download it now?"
		if status.LocalSize > 0 || status.UpdateAvailable {
			title = "CYP database update available"
			message = fmt.Sprintf("A newer or incomplete CYP/P450 database is available.\n\nLocal file: %s\nDownload/update it now?", status.LocalPath)
		}
		pending := tui.MainSpeciesPreflightStatus{Title: title, Message: message}
		if !download {
			return pending, nil
		}
		err = client.DownloadDatabase(ctx, func(p cyp.DownloadProgress) {
			if progress != nil {
				progress(tui.MainSpeciesPreflightProgress{Current: p.Current, Total: p.Total, Message: p.Message})
			}
		})
		if err != nil {
			return pending, err
		}
		return tui.MainSpeciesPreflightStatus{Ready: true}, nil
	}
}

func isMainInterfaceBack(err error) bool {
	return errors.Is(err, prompt.ErrBackToDatabaseSelection) ||
		errors.Is(err, prompt.ErrBackToModeSelection) ||
		errors.Is(err, prompt.ErrBackToSpeciesSelection) ||
		errors.Is(err, prompt.ErrBackToQueryInput) ||
		errors.Is(err, prompt.ErrBackToRowSelection) ||
		errors.Is(err, prompt.ErrBackToBlastProgram) ||
		errors.Is(err, tui.ErrTaskCancelled)
}

func (w *BlastWizard) mainInterfaceSpeciesOptionsLoader(parent context.Context) tui.MainSpeciesLoader {
	return func(ctx context.Context, request tui.MainSpeciesRequest) ([]tui.MainSpeciesOption, error) {
		if parent != nil {
			ctx = mergeContexts(parent, ctx)
		}
		mode := ModeKeyword
		if strings.EqualFold(request.Mode, "blast") {
			mode = ModeBlast
		}
		src, err := w.mainInterfaceDataSource(request.DatabaseID)
		if err != nil {
			return nil, err
		}
		candidates, err := w.mainInterfaceSpeciesCandidates(ctx, src, mode)
		if err != nil {
			return nil, err
		}
		options := make([]tui.MainSpeciesOption, 0, len(candidates))
		for _, candidate := range candidates {
			options = append(options, tui.MainSpeciesOption{
				Key:         mainInterfaceSpeciesKey(candidate),
				Label:       mainInterfaceSpeciesShortLabel(candidate),
				Description: mainInterfaceSpeciesDescription(candidate),
				SearchText:  strings.TrimSpace(mainInterfaceSpeciesSearchText(candidate) + " " + candidate.GroupKey),
				Disabled:    candidate.Disabled,
			})
		}
		return options, nil
	}
}

func (w *BlastWizard) mainInterfaceSpeciesCandidates(ctx context.Context, src source.DataSource, mode QueryMode) ([]model.SpeciesCandidate, error) {
	candidates, err := w.speciesCandidatesForSource(ctx, src, nil)
	if err != nil {
		return nil, err
	}
	filtered := candidates
	switch typed := src.(type) {
	case *tair.Client:
		filtered = typed.FilterCandidatesForMode(candidates, string(mode))
	}
	if len(filtered) > 0 {
		return filtered, nil
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no species candidates were returned for %s", databaseDisplayName(src.Name()))
	}
	return nil, fmt.Errorf("no %s candidates are currently usable in %s mode", strings.ToUpper(strings.TrimSpace(src.Name())), strings.ToUpper(string(mode)))
}

func (w *BlastWizard) runMainExploreAction(ctx context.Context, tool string) error {
	switch strings.TrimSpace(tool) {
	case "tair_family":
		src := tair.NewClient(w.httpClient)
		w.source = src
		w.pendingMode = ModeFamily
		w.prompt.SetDatabaseContext(databaseDisplayName(src.Name()))
		candidates, err := w.loadSpeciesCandidatesForMode(ctx, ModeFamily)
		if err != nil {
			return err
		}
		selected, err := w.selectSpecies(candidates)
		if err != nil {
			return err
		}
		return w.runFamilyMode(ctx, selected)
	default:
		return w.runStartupTool(tool)
	}
}

func (w *BlastWizard) loadMainSpeciesCandidatesWithProgress(ctx context.Context, src source.DataSource, mode QueryMode) ([]model.SpeciesCandidate, error) {
	run := func(taskCtx context.Context, update func(string)) ([]model.SpeciesCandidate, error) {
		if update != nil {
			update("Loading species and release information...")
		}
		return w.speciesCandidatesForSource(taskCtx, src, nil)
	}
	if w.suppressTaskModals {
		return run(ctx, nil)
	}
	return tui.RunTaskValueContext(tui.TaskPage{
		Path:        w.tuiPath(mainInterfaceModeLabel(mode), "Loading species"),
		Title:       "Loading " + databaseDisplayName(src.Name()) + " species",
		Description: "Reading the available species and release metadata before continuing.",
		Initial:     "Loading species and release information...",
		CancelError: prompt.ErrBackToQueryInput,
	}, func(taskCtx context.Context, update func(string)) ([]model.SpeciesCandidate, error) {
		return run(mergeContexts(ctx, taskCtx), update)
	})
}

func mainInterfaceModeLabel(mode QueryMode) string {
	switch mode {
	case ModeBlast:
		return "BLAST"
	case ModeFamily:
		return "Family"
	case ModeKeyword:
		return "Keyword"
	default:
		return strings.ToUpper(strings.TrimSpace(string(mode)))
	}
}

func (w *BlastWizard) searchMainKeywordGroupsWithProgress(ctx context.Context, selected model.SpeciesCandidate, keywords []string, wide bool) ([]model.KeywordSearchGroup, error) {
	run := func(taskCtx context.Context, update func(int, string)) ([]model.KeywordSearchGroup, error) {
		return w.searchKeywordGroupsWithProgress(taskCtx, selected, keywords, nil, wide, update)
	}
	if w.suppressTaskModals {
		return run(ctx, nil)
	}
	return tui.RunProgressTaskValueContext(tui.TaskPage{
		Path:        w.tuiPath("Keyword", "Searching"),
		Title:       "Searching keyword rows",
		Description: "Searching every keyword row and keeping its source and release context.",
		Initial:     "Searching keyword rows...",
		Total:       len(keywords),
		CancelError: prompt.ErrBackToQueryInput,
	}, func(taskCtx context.Context, update func(int, string)) ([]model.KeywordSearchGroup, error) {
		return run(mergeContexts(ctx, taskCtx), update)
	})
}

func (w *BlastWizard) searchMainCYPKeywordRowsWithProgress(ctx context.Context, src source.DataSource, rows []tui.MainKeywordRow, wide bool) ([]model.KeywordSearchGroup, error) {
	run := func(taskCtx context.Context, update func(string)) ([]model.KeywordSearchGroup, error) {
		if update != nil {
			update(fmt.Sprintf("Searching CYP rows... 0/%d", len(rows)))
		}
		groups, err := w.searchCYPKeywordRows(taskCtx, src, rows, wide)
		if update != nil && err == nil {
			update(fmt.Sprintf("Searched CYP rows... %d/%d", len(rows), len(rows)))
		}
		return groups, err
	}
	if w.suppressTaskModals {
		return run(ctx, nil)
	}
	return tui.RunTaskValueContext(tui.TaskPage{
		Path:        w.tuiPath("Keyword", "Searching CYP"),
		Title:       "Searching CYP rows",
		Description: "Searching the local CYP/P450 database for every configured row.",
		Initial:     "Searching CYP rows...",
		Total:       len(rows),
		CancelError: prompt.ErrBackToQueryInput,
	}, func(taskCtx context.Context, update func(string)) ([]model.KeywordSearchGroup, error) {
		return run(mergeContexts(ctx, taskCtx), update)
	})
}

func (w *BlastWizard) runMainKeywordAction(ctx context.Context, state tui.MainInterfaceState, wide bool) error {
	state = tui.NormalizeMainInterfaceState(state)
	src, err := w.mainInterfaceDataSource(state.Keyword.DatabaseID)
	if err != nil {
		return err
	}
	w.source = src
	if client, ok := src.(*cyp.Client); ok {
		if err := w.ensureCYPDatabaseInteractive(ctx, client, prompt.ErrBackToDatabaseSelection); err != nil {
			return err
		}
	}
	w.pendingMode = ModeKeyword
	w.prompt.SetDatabaseContext(databaseDisplayName(src.Name()))
	w.setBlastProgramContext("")
	selected := model.SpeciesCandidate{}
	if strings.EqualFold(src.Name(), "cyp") {
		selected, err = w.mainInterfaceSelectedSpecies(ctx, src, ModeKeyword, state.Keyword.SpeciesKey, state.Keyword.SpeciesLabel, state.Keyword.SearchTypeID)
		if err != nil {
			state.Keyword.DatabaseID = "phytozome"
			state.Keyword.SearchTypeID = "keyword"
			state.Keyword.SpeciesKey, state.Keyword.SpeciesLabel = "", ""
			return mainInterfaceStateUpdate{state: state}
		}
	}
	rows, rowIndexes := mainKeywordRowsForWorkflow(state.Keyword.Rows)
	if len(rows) == 0 {
		return w.showInfo("Keyword input", "Keyword input was empty. Please enter at least one search term.", prompt.ErrBackToQueryInput)
	}
	if mainInterfaceSourceUsesPerRowSpecies(src, ModeKeyword) && !strings.EqualFold(src.Name(), "cyp") {
		resolvedRows, speciesByRow, resolveErr := w.resolveMainKeywordRowSpecies(ctx, src, state.Keyword, rows)
		if resolveErr != nil {
			return resolveErr
		}
		rows = resolvedRows
		return w.runMainKeywordRowsBySpecies(ctx, state, rows, rowIndexes, speciesByRow, wide)
	}
	keywords := make([]string, 0, len(rows))
	manualLabels := make([]string, 0, len(rows))
	manualGeneLoci := make([]string, 0, len(rows))
	for _, row := range rows {
		keywords = append(keywords, row.SearchTerm)
		manualLabels = append(manualLabels, row.SymbolName)
		manualGeneLoci = append(manualGeneLoci, row.GeneLocus)
	}
	if strings.EqualFold(src.Name(), "cyp") {
		lastKey, lastLabel := "", ""
		for i := range rows {
			if state.Keyword.SpeciesMode == "all" || (state.Keyword.SpeciesMode == "fallback" && strings.TrimSpace(rows[i].SpeciesLabel) == "") {
				rows[i].SpeciesKey = state.Keyword.FallbackSpeciesKey
				rows[i].SpeciesLabel = state.Keyword.FallbackSpeciesLabel
			}
			if strings.TrimSpace(rows[i].SpeciesKey) == "" {
				if state.Keyword.SpeciesMode == "custom" && lastKey != "" {
					rows[i].SpeciesKey = lastKey
					rows[i].SpeciesLabel = lastLabel
				} else {
					return w.showInfo("CYP species", fmt.Sprintf("Row %d has no species. Set a row species or choose a fallback species.", i+1), prompt.ErrBackToQueryInput)
				}
			}
			lastKey, lastLabel = rows[i].SpeciesKey, rows[i].SpeciesLabel
			selectedForRow := selected
			if strings.TrimSpace(rows[i].SpeciesKey) != "" {
				selectedForRow = model.SpeciesCandidate{JBrowseName: rows[i].SpeciesKey, GenomeLabel: rows[i].SpeciesLabel}
			}
			_ = selectedForRow
		}
		groups, searchErr := w.searchMainCYPKeywordRowsWithProgress(ctx, src, rows, wide)
		if searchErr != nil {
			return searchErr
		}
		autoIdentifyLabels := false
		if missing := mainKeywordMissingSymbolIndexes(state.Keyword.Rows, rowIndexes); len(missing) > 0 {
			choice, choiceErr := w.confirmMainAutoIdentify("Symbol name", true, "Some CYP rows have no Symbol name. Auto identify the blank Symbol name cells using the standard symbol-name database?", true)
			if choiceErr != nil {
				return choiceErr
			}
			switch choice {
			case mainAutoIdentifyClose:
				return prompt.ErrBackToQueryInput
			case mainAutoIdentifyAuto:
				autoIdentifyLabels = true
			}
		}
		// CYP follows the same standard symbol-name workflow as every other
		// database. The shared resolver/ranker runs first; the CYP PGD symbol is
		// used only by its explicit fallback path when no ranked alias exists.
		return w.executeMainKeywordRows(ctx, selected, keywords, manualLabels, manualGeneLoci, wide, autoIdentifyLabels, false, groups)
	}
	needsLabelAuto := mainKeywordMissingSymbolIndexes(state.Keyword.Rows, rowIndexes)
	needsGeneLocusAuto := []int(nil)
	if _, ok := src.(*ncbi.Client); ok && ncbi.SearchTypeByID(state.Keyword.SearchTypeID).ShowsGeneLocus {
		needsGeneLocusAuto = mainKeywordMissingGeneLocusIndexes(state.Keyword.Rows, rowIndexes)
	}
	var preloadedGroups []model.KeywordSearchGroup
	var preloaded bool
	var stateChanged bool
	var ncbiRecoveryDeferred bool
	priorityDatabase := strings.ToLower(strings.TrimSpace(state.Keyword.GeneLocusPriorityDatabase))
	if priorityDatabase == "" && state.Keyword.PLAZAGeneLocusPriority {
		priorityDatabase = tui.GeneLocusPriorityPLAZA
	}
	selectiveGeneLocusFallback := make([]string, len(manualGeneLoci))
	if _, isNCBI := src.(*ncbi.Client); isNCBI && ncbi.SearchTypeByID(state.Keyword.SearchTypeID).ShowsGeneLocus && priorityDatabase == tui.GeneLocusPriorityNone {
		fallbackIndexes := mainKeywordGeneLocusFallbackIndexes(rows)
		if len(fallbackIndexes) > 0 {
			choice, choiceErr := w.confirmMainGeneLocusFallback(len(fallbackIndexes))
			if choiceErr != nil {
				return choiceErr
			}
			if choice != mainAutoIdentifyAuto {
				return prompt.ErrBackToQueryInput
			}
			for _, index := range fallbackIndexes {
				keywords[index] = manualGeneLoci[index]
				selectiveGeneLocusFallback[index] = manualGeneLoci[index]
			}
		}
	}
	if _, isNCBI := src.(*ncbi.Client); isNCBI && priorityDatabase == tui.GeneLocusPriorityNone && !hasNonEmptyStrings(selectiveGeneLocusFallback) {
		// Ordinary NCBI mode must expose the row's strict Gene-locus choice
		// between the complete Search term and query recovery, so preload the
		// complete searches without invoking recovery here.
		preloadedGroups, err = w.searchOrdinaryNCBICompleteTerms(ctx, selected, keywords, wide)
		if err != nil {
			return err
		}
		preloaded = true
		ncbiRecoveryDeferred = true
	}
	geneLociForSearch := manualGeneLoci
	if priorityDatabase == tui.GeneLocusPriorityNone {
		geneLociForSearch = selectiveGeneLocusFallback
	}
	if _, isNCBI := src.(*ncbi.Client); isNCBI && ncbi.SearchTypeByID(state.Keyword.SearchTypeID).ShowsGeneLocus && (priorityDatabase == tui.GeneLocusPriorityNCBI || priorityDatabase == tui.GeneLocusPriorityPLAZA || hasNonEmptyStrings(selectiveGeneLocusFallback)) {
		searchDatabase := priorityDatabase
		if searchDatabase == tui.GeneLocusPriorityNone {
			searchDatabase = tui.GeneLocusPriorityNCBI
		}
		preloadedGroups, err = w.searchMainKeywordGroupsWithGeneLocusPriority(ctx, selected, keywords, geneLociForSearch, wide, searchDatabase)
		if err != nil {
			return err
		}
		preloadedGroups, err = w.applyNCBIReplacementChoicesWithProgress(ctx, selected, preloadedGroups)
		if err != nil {
			return err
		}
		preloaded = true
	}
	if len(needsLabelAuto) > 0 {
		choice, err := w.confirmMainAutoIdentify("Symbol name", true, "Some rows have a search term but no Symbol name. Auto identify the blank Symbol name cells before search?", true)
		if err != nil {
			return err
		}
		switch choice {
		case mainAutoIdentifyClose:
			return prompt.ErrBackToQueryInput
		case mainAutoIdentifyAuto:
			if !preloaded {
				preloadedGroups, err = w.loadMainKeywordGroupsForAutoIdentify(ctx, selected, keywords, wide)
				if err != nil {
					return err
				}
				preloaded = true
			}
			identifications, err := w.autoIdentifyKeywordLabelsWithProgress(ctx, selected, preloadedGroups)
			if err != nil {
				return err
			}
			mainApplyKeywordSymbolIdentifications(&state, rowIndexes, needsLabelAuto, identifications)
			stateChanged = true
		}
	}
	if len(needsGeneLocusAuto) > 0 {
		choice, err := w.confirmMainAutoIdentify("Gene locus", true, "Some rows have a search term but no Gene locus. Auto identify the blank Gene locus cells before search?", true)
		if err != nil {
			return err
		}
		switch choice {
		case mainAutoIdentifyClose:
			return prompt.ErrBackToQueryInput
		case mainAutoIdentifyAuto:
			if !preloaded {
				preloadedGroups, err = w.loadMainKeywordGroupsForAutoIdentify(ctx, selected, keywords, wide)
				if err != nil {
					return err
				}
				preloaded = true
			}
			if err := w.autoIdentifyNCBIKeywordGeneLociWithProgress(ctx, preloadedGroups); err != nil {
				return err
			}
			mainApplyKeywordGeneLoci(&state, rowIndexes, needsGeneLocusAuto, preloadedGroups)
			stateChanged = true
		}
	}
	if stateChanged {
		state.ActiveTab = "keyword"
		return mainInterfaceStateUpdate{state: state}
	}
	if ncbiRecoveryDeferred {
		preloadedGroups, err = w.resolveOrdinaryNCBIEmptyResults(ctx, selected, preloadedGroups, manualGeneLoci, wide)
		if err != nil {
			return err
		}
	}
	return w.executeMainKeywordRows(ctx, selected, keywords, manualLabels, manualGeneLoci, wide, false, false, preloadedGroups)
}

// mainInterfaceSourceUsesPerRowSpecies is deliberately narrower than "not
// CYP": NCBI searches are cross-species and must never enter the shared
// row-species resolver.  Phytozome, Lemna, TAIR, and CYP are the only main
// workflow sources that use the Custom/Set all/Set remaining mechanism.
func mainInterfaceSourceUsesPerRowSpecies(src source.DataSource, mode QueryMode) bool {
	if src == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(src.Name())) {
	case "phytozome", "lemna", "tair", "cyp":
		return mode == ModeKeyword || mode == ModeBlast
	default:
		return false
	}
}

func (w *BlastWizard) resolveMainKeywordRowSpecies(ctx context.Context, src source.DataSource, state tui.MainKeywordState, rows []tui.MainKeywordRow) ([]tui.MainKeywordRow, map[int]model.SpeciesCandidate, error) {
	candidates, err := w.loadMainSpeciesCandidatesWithProgress(ctx, src, ModeKeyword)
	if err != nil {
		return nil, nil, err
	}
	byRow := make(map[int]model.SpeciesCandidate, len(rows))
	lastKey, lastLabel := state.FallbackSpeciesKey, state.FallbackSpeciesLabel
	for i := range rows {
		if state.SpeciesMode != "custom" || strings.TrimSpace(rows[i].SpeciesLabel) == "" {
			rows[i].SpeciesKey, rows[i].SpeciesLabel = lastKey, lastLabel
		}
		if strings.TrimSpace(rows[i].SpeciesKey) == "" && strings.TrimSpace(rows[i].SpeciesLabel) != "" {
			rows[i].SpeciesKey = rows[i].SpeciesLabel
		}
		if strings.TrimSpace(rows[i].SpeciesKey) == "" && strings.TrimSpace(rows[i].SpeciesLabel) == "" {
			return nil, nil, fmt.Errorf("row %d has no species", i+1)
		}
		selected := model.SpeciesCandidate{JBrowseName: rows[i].SpeciesKey, GenomeLabel: rows[i].SpeciesLabel}
		for _, candidate := range candidates {
			if mainInterfaceSpeciesKey(candidate) == rows[i].SpeciesKey || strings.EqualFold(candidate.DisplayLabel(), rows[i].SpeciesLabel) || strings.EqualFold(mainInterfaceSpeciesShortLabel(candidate), rows[i].SpeciesLabel) {
				selected = candidate
				break
			}
		}
		byRow[i] = selected
		lastKey, lastLabel = rows[i].SpeciesKey, rows[i].SpeciesLabel
	}
	return rows, byRow, nil
}

func (w *BlastWizard) runMainKeywordRowsBySpecies(ctx context.Context, state tui.MainInterfaceState, rows []tui.MainKeywordRow, rowIndexes []int, speciesByRow map[int]model.SpeciesCandidate, wide bool) error {
	results, err := w.searchMainKeywordRowsBySpeciesWithProgress(ctx, rows, speciesByRow, wide)
	if err != nil {
		return err
	}
	groups := make([]model.KeywordSearchGroup, len(rows))
	keywords := make([]string, len(rows))
	labels := make([]string, len(rows))
	loci := make([]string, len(rows))
	for i, row := range rows {
		keywords[i] = row.SearchTerm
		labels[i] = row.SymbolName
		loci[i] = row.GeneLocus
		groups[i] = model.KeywordSearchGroup{SearchTerm: row.SearchTerm, Rows: results[i].rows, SearchStartedAt: results[i].started, SearchEndedAt: results[i].ended, SearchDurationMS: results[i].ended.Sub(results[i].started).Milliseconds()}
	}
	selected := speciesByRow[0]
	needsLabelAuto := mainKeywordMissingSymbolIndexes(state.Keyword.Rows, rowIndexes)
	if len(needsLabelAuto) > 0 {
		choice, choiceErr := w.confirmMainAutoIdentify("Symbol name", true, "Some rows have a search term but no Symbol name. Auto identify the blank Symbol name cells before search?", true)
		if choiceErr != nil {
			return choiceErr
		}
		switch choice {
		case mainAutoIdentifyClose:
			return prompt.ErrBackToQueryInput
		case mainAutoIdentifyAuto:
			identifications, identifyErr := w.autoIdentifyKeywordLabelsWithProgress(ctx, selected, groups)
			if identifyErr != nil {
				return identifyErr
			}
			mainApplyKeywordSymbolIdentifications(&state, rowIndexes, needsLabelAuto, identifications)
			state.ActiveTab = "keyword"
			return mainInterfaceStateUpdate{state: state}
		}
	}
	return w.executeMainKeywordRows(ctx, selected, keywords, labels, loci, wide, false, false, groups)
}

func (w *BlastWizard) searchMainKeywordRowsBySpeciesWithProgress(ctx context.Context, rows []tui.MainKeywordRow, speciesByRow map[int]model.SpeciesCandidate, wide bool) ([]keywordSearchResult, error) {
	run := func(taskCtx context.Context, update func(int, string)) ([]keywordSearchResult, error) {
		results := make([]keywordSearchResult, len(rows))
		workers := keywordSearchWorkerCountForSource(w.source, speciesByRow[0], len(rows))
		if workers < 1 {
			workers = 1
		}
		if workers > len(rows) {
			workers = len(rows)
		}
		jobs := make(chan int)
		var wg sync.WaitGroup
		var firstErr error
		var mu sync.Mutex
		completed := 0
		for n := 0; n < workers; n++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					started := time.Now()
					got, err := w.searchKeywordRowsWithTimeout(taskCtx, speciesByRow[i], rows[i].SearchTerm, wide)
					results[i] = keywordSearchResult{index: i, started: started, ended: time.Now(), rows: got, err: err}
					mu.Lock()
					completed++
					current := completed
					if err != nil {
						if firstErr == nil {
							firstErr = err
						}
					}
					mu.Unlock()
					safeProgress(update)(current, fmt.Sprintf("Searched keyword rows... %d/%d", current, len(rows)))
				}
			}()
		}
		for i := range rows {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
		if firstErr != nil {
			return nil, firstErr
		}
		return results, nil
	}
	if w.suppressTaskModals {
		return run(ctx, nil)
	}
	return tui.RunProgressTaskValueContext(tui.TaskPage{
		Path:        w.tuiPath("Keyword", "Searching species rows"),
		Title:       "Searching species rows",
		Description: "Searching each row against its selected species and release.",
		Initial:     "Searching keyword rows...",
		Total:       len(rows),
		CancelError: prompt.ErrBackToQueryInput,
	}, func(taskCtx context.Context, update func(int, string)) ([]keywordSearchResult, error) {
		return run(mergeContexts(ctx, taskCtx), update)
	})
}

func (w *BlastWizard) searchOrdinaryNCBICompleteTerms(ctx context.Context, selected model.SpeciesCandidate, keywords []string, wide bool) ([]model.KeywordSearchGroup, error) {
	return tui.RunProgressTaskValueContext(tui.TaskPage{
		Path:        w.tuiPath("Keyword", "Searching"),
		Title:       "Searching complete NCBI terms",
		Description: "Searching every complete Search term before Gene locus or identifier recovery.",
		Initial:     "Searching complete NCBI terms...",
		Total:       len(keywords),
		CancelError: prompt.ErrBackToQueryInput,
	}, func(taskCtx context.Context, update func(int, string)) ([]model.KeywordSearchGroup, error) {
		return w.searchOrdinaryNCBICompleteTermsProgress(mergeContexts(ctx, taskCtx), selected, keywords, wide, update)
	})
}

func (w *BlastWizard) searchOrdinaryNCBICompleteTermsProgress(ctx context.Context, selected model.SpeciesCandidate, keywords []string, wide bool, update func(int, string)) ([]model.KeywordSearchGroup, error) {
	results := make([]keywordSearchResult, len(keywords))
	workers := keywordSearchWorkerCountForSource(w.source, selected, len(keywords))
	if workers < 1 {
		workers = 1
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	var progressMu sync.Mutex
	completed := 0
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range jobs {
				started := time.Now()
				rows, err := w.searchKeywordRowsWithTimeout(ctx, selected, keywords[index], wide)
				results[index] = keywordSearchResult{index: index, started: started, ended: time.Now(), rows: rows, err: err}
				progressMu.Lock()
				completed++
				current := completed
				progressMu.Unlock()
				safeProgress(update)(current, fmt.Sprintf("Searched complete NCBI terms... %d/%d", current, len(keywords)))
			}
		}()
	}
	for index := range keywords {
		if ctx.Err() != nil {
			break
		}
		jobs <- index
	}
	close(jobs)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for index, result := range results {
		if result.err != nil {
			return nil, &keywordSearchRecoveryError{Result: result, Keyword: keywords[index], Index: index, Total: len(keywords), Err: result.err}
		}
		w.storeKeywordRowsForCurrentSource(selected, keywords[index], result.rows)
	}
	return buildKeywordSearchGroups(keywords, nil, results, wide), nil
}

func (w *BlastWizard) searchCYPKeywordRows(ctx context.Context, src source.DataSource, rows []tui.MainKeywordRow, wide bool) ([]model.KeywordSearchGroup, error) {
	_ = wide
	results := make([]keywordSearchResult, len(rows))
	workers := 4
	if len(rows) < workers {
		workers = len(rows)
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	var firstErr error
	var errMu sync.Mutex
	for n := 0; n < workers; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if err := ctx.Err(); err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
					continue
				}
				// SpeciesKey is a UI identity composed of several candidate fields;
				// CYP's local index is keyed by the displayed species name. Passing the
				// composite key made every row miss and the recovery dialog reported
				// the synthetic "All CYP species" selection.
				speciesName := strings.TrimSpace(rows[i].SpeciesLabel)
				if speciesName == "" {
					speciesName = strings.TrimSpace(rows[i].SpeciesKey)
				}
				species := model.SpeciesCandidate{JBrowseName: speciesName, GenomeLabel: speciesName}
				started := time.Now()
				searchTerm := strings.TrimSpace(rows[i].GeneLocus)
				usedGeneLocus := searchTerm != ""
				if searchTerm == "" {
					searchTerm = rows[i].SearchTerm
				}
				var got []model.KeywordResultRow
				var err error
				if locusSearcher, ok := src.(interface {
					SearchKeywordRowsByGeneLocus(context.Context, model.SpeciesCandidate, string) ([]model.KeywordResultRow, error)
				}); ok && usedGeneLocus {
					got, err = locusSearcher.SearchKeywordRowsByGeneLocus(ctx, species, searchTerm)
				} else {
					got, err = src.SearchKeywordRows(ctx, species, searchTerm)
				}
				if err == nil && usedGeneLocus {
					exact := got[:0]
					for _, resultRow := range got {
						if strings.EqualFold(strings.TrimSpace(resultRow.GeneLocus), searchTerm) || strings.EqualFold(strings.TrimSpace(resultRow.GeneIdentifier), searchTerm) {
							exact = append(exact, resultRow)
						}
					}
					got = exact
				}
				if err == nil && len(got) == 0 && usedGeneLocus {
					got, err = src.SearchKeywordRows(ctx, species, rows[i].SearchTerm)
					usedGeneLocus = false
				}
				for rowIndex := range got {
					if strings.TrimSpace(got[rowIndex].SearchTerm) == "" || got[rowIndex].SearchTerm == searchTerm {
						got[rowIndex].SearchTerm = rows[i].SearchTerm
					}
					if usedGeneLocus {
						got[rowIndex].SearchType = "CYP Gene locus exact"
						if got[rowIndex].ExtraColumns == nil {
							got[rowIndex].ExtraColumns = make(map[string]string)
						}
						got[rowIndex].ExtraColumns["cyp_match_method"] = "exact Gene locus"
						got[rowIndex].ExtraColumns["cyp_matched_search_term"] = searchTerm
					}
				}
				results[i] = keywordSearchResult{index: i, started: started, ended: time.Now(), rows: got, err: err}
				if err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
				}
			}
		}()
	}
	for i := range rows {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	out := make([]model.KeywordSearchGroup, len(rows))
	for i, r := range rows {
		out[i] = model.KeywordSearchGroup{SearchTerm: r.SearchTerm, Rows: results[i].rows, SearchStartedAt: results[i].started, SearchEndedAt: results[i].ended, SearchDurationMS: results[i].ended.Sub(results[i].started).Milliseconds()}
	}
	return out, nil
}

func (w *BlastWizard) loadMainKeywordGroupsForAutoIdentify(ctx context.Context, selected model.SpeciesCandidate, keywords []string, wide bool) ([]model.KeywordSearchGroup, error) {
	groups, err := w.searchMainKeywordGroupsWithProgress(ctx, selected, keywords, wide)
	if err != nil {
		return nil, err
	}
	return w.applyNCBIReplacementChoicesWithProgress(ctx, selected, groups)
}

func (w *BlastWizard) searchMainKeywordGroupsWithPLAZAPriority(ctx context.Context, selected model.SpeciesCandidate, keywords []string, geneLoci []string, wide bool) ([]model.KeywordSearchGroup, error) {
	return w.searchMainKeywordGroupsWithGeneLocusPriority(ctx, selected, keywords, geneLoci, wide, tui.GeneLocusPriorityPLAZA)
}

func (w *BlastWizard) searchMainKeywordGroupsWithGeneLocusPriority(ctx context.Context, selected model.SpeciesCandidate, keywords []string, geneLoci []string, wide bool, priorityDatabase string) ([]model.KeywordSearchGroup, error) {
	priorityDatabase = strings.ToLower(strings.TrimSpace(priorityDatabase))
	if priorityDatabase != tui.GeneLocusPriorityNCBI && priorityDatabase != tui.GeneLocusPriorityPLAZA {
		return nil, fmt.Errorf("unsupported Gene locus priority database %q", priorityDatabase)
	}
	databaseLabel := "NCBI"
	if priorityDatabase == tui.GeneLocusPriorityPLAZA {
		databaseLabel = "PLAZA"
	}
	skipped := make(map[int]bool)
	for {
		groups, err := tui.RunProgressTaskValueContext(tui.TaskPage{
			Path:        w.tuiPath("Keyword", "Searching"),
			Title:       "Searching " + databaseLabel + " and NCBI keyword terms",
			Description: "Using " + databaseLabel + " Gene locus priority where a locus is available.",
			Initial:     "Searching " + databaseLabel + " and NCBI keyword terms...",
			Total:       len(keywords),
			CancelError: prompt.ErrBackToQueryInput,
		}, func(taskCtx context.Context, update func(int, string)) ([]model.KeywordSearchGroup, error) {
			return w.searchMainKeywordGroupsWithGeneLocusPriorityProgressSkipping(mergeContexts(ctx, taskCtx), selected, keywords, geneLoci, wide, priorityDatabase, skipped, update)
		})
		if err == nil {
			return groups, nil
		}
		var recoverErr *keywordSearchRecoveryError
		if !errors.As(err, &recoverErr) {
			return nil, err
		}
		action, actionErr := w.prompt.FetchErrorAction(recoverErr.Error(), prompt.ErrBackToQueryInput)
		if actionErr != nil {
			return nil, actionErr
		}
		decision, navErr := interpretRecoveryAction(action, prompt.ErrBackToQueryInput, true)
		if navErr != nil {
			return nil, navErr
		}
		if decision == recoverySkip {
			skipped[recoverErr.Index] = true
		}
	}
}

func (w *BlastWizard) searchMainKeywordGroupsWithPLAZAPriorityProgress(ctx context.Context, selected model.SpeciesCandidate, keywords []string, geneLoci []string, wide bool, update func(int, string)) ([]model.KeywordSearchGroup, error) {
	return w.searchMainKeywordGroupsWithGeneLocusPriorityProgress(ctx, selected, keywords, geneLoci, wide, tui.GeneLocusPriorityPLAZA, update)
}

func (w *BlastWizard) searchMainKeywordGroupsWithGeneLocusPriorityProgress(ctx context.Context, selected model.SpeciesCandidate, keywords []string, geneLoci []string, wide bool, priorityDatabase string, update func(int, string)) ([]model.KeywordSearchGroup, error) {
	return w.searchMainKeywordGroupsWithGeneLocusPriorityProgressSkipping(ctx, selected, keywords, geneLoci, wide, priorityDatabase, nil, update)
}

func (w *BlastWizard) searchMainKeywordGroupsWithGeneLocusPriorityProgressSkipping(ctx context.Context, selected model.SpeciesCandidate, keywords []string, geneLoci []string, wide bool, priorityDatabase string, skipped map[int]bool, update func(int, string)) ([]model.KeywordSearchGroup, error) {
	if len(keywords) != len(geneLoci) {
		return nil, fmt.Errorf("Gene locus values (%d) do not match keyword rows (%d)", len(geneLoci), len(keywords))
	}
	progress := safeProgress(update)
	results := make([]keywordSearchResult, len(keywords))
	var lookup *plaza.Client
	if priorityDatabase == tui.GeneLocusPriorityPLAZA {
		lookup = plaza.NewClient(w.httpClient)
	}
	workers := keywordSearchWorkerCountForSource(w.source, selected, len(keywords))
	if workers < 1 {
		workers = 1
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	var progressMu sync.Mutex
	completed := 0
	advance := func() {
		progressMu.Lock()
		completed++
		current := completed
		progressMu.Unlock()
		progress(current, fmt.Sprintf("Searched keyword terms... %d/%d", current, len(keywords)))
	}
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range jobs {
				started := time.Now()
				if skipped[index] {
					results[index] = keywordSearchResult{index: index, started: started, ended: time.Now()}
					advance()
					continue
				}
				var rows []model.KeywordResultRow
				var err error
				if locus := strings.TrimSpace(geneLoci[index]); locus != "" {
					// Priority lookup failures are deliberately non-fatal: the original
					// search term remains the documented per-row fallback.
					if priorityDatabase == tui.GeneLocusPriorityPLAZA && lookup != nil {
						rows, _ = lookup.SearchGeneLocus(ctx, locus)
					} else if priorityDatabase == tui.GeneLocusPriorityNCBI {
						if locusSearcher, ok := w.source.(interface {
							SearchKeywordRowsByGeneLocus(context.Context, model.SpeciesCandidate, string) ([]model.KeywordResultRow, error)
						}); ok {
							rows, _ = locusSearcher.SearchKeywordRowsByGeneLocus(ctx, selected, locus)
						} else {
							rows, _ = w.searchKeywordRowsWithTimeout(ctx, selected, locus, wide)
						}
						if len(rows) > 0 {
							for rowIndex := range rows {
								rows[rowIndex].SearchType = "NCBI Gene locus priority"
							}
						}
					}
				}
				if len(rows) == 0 {
					rows, err = w.searchKeywordRowsWithTimeout(ctx, selected, keywords[index], wide)
				}
				if err == nil && len(rows) == 0 {
					rows, err = recoverNCBIEmptyKeywordRows(ctx, w.source, selected, keywords[index])
				}
				if err == nil && len(rows) == 0 {
					err = keywordNoRowsError{Keyword: keywords[index]}
				}
				results[index] = keywordSearchResult{index: index, started: started, ended: time.Now(), rows: rows, err: err}
				advance()
			}
		}()
	}
	for index := range keywords {
		if err := ctx.Err(); err != nil {
			break
		}
		jobs <- index
	}
	close(jobs)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for index, result := range results {
		if result.err != nil {
			return nil, &keywordSearchRecoveryError{Result: result, Keyword: keywords[index], Index: index, Total: len(keywords), Err: result.err}
		}
		w.storeKeywordRowsForCurrentSource(selected, keywords[index], result.rows)
	}
	return buildKeywordSearchGroups(keywords, nil, results, wide), nil
}

func (w *BlastWizard) resolveOrdinaryNCBIEmptyResults(ctx context.Context, selected model.SpeciesCandidate, groups []model.KeywordSearchGroup, geneLoci []string, wide bool) ([]model.KeywordSearchGroup, error) {
	out := cloneKeywordSearchGroups(groups)
	withLocus := make([]int, 0)
	withoutLocus := make([]int, 0)
	for index := range out {
		if len(out[index].Rows) > 0 {
			continue
		}
		if index < len(geneLoci) && strings.TrimSpace(geneLoci[index]) != "" {
			withLocus = append(withLocus, index)
		} else {
			withoutLocus = append(withoutLocus, index)
		}
	}
	useLocus := false
	if len(withLocus) > 0 {
		choice, err := w.confirmMainGeneLocusAfterSearchMiss(len(withLocus))
		if err != nil {
			return nil, err
		}
		useLocus = choice == mainAutoIdentifyAuto
	}
	return tui.RunProgressTaskValueContext(tui.TaskPage{
		Path:        w.tuiPath("Keyword", "NCBI recovery"),
		Title:       "Recovering empty NCBI rows",
		Description: "Trying the selected strict Gene locus choice, then bounded identifier candidates only for rows that still have no result.",
		Initial:     "Recovering empty NCBI rows...",
		CancelError: prompt.ErrBackToQueryInput,
	}, func(taskCtx context.Context, _ func(int, string)) ([]model.KeywordSearchGroup, error) {
		return w.resolveOrdinaryNCBIEmptyResultsWithChoice(mergeContexts(ctx, taskCtx), selected, out, geneLoci, wide, withLocus, withoutLocus, useLocus)
	})
}

func (w *BlastWizard) resolveOrdinaryNCBIEmptyResultsWithChoice(ctx context.Context, selected model.SpeciesCandidate, out []model.KeywordSearchGroup, geneLoci []string, wide bool, withLocus []int, withoutLocus []int, useLocus bool) ([]model.KeywordSearchGroup, error) {
	for _, index := range withLocus {
		if useLocus {
			rows, err := searchExactNCBIGeneLocus(ctx, w.source, selected, geneLoci[index], wide, w)
			if err != nil {
				return nil, err
			}
			if len(rows) > 0 {
				for rowIndex := range rows {
					rows[rowIndex].SearchTerm = out[index].SearchTerm
					rows[rowIndex].SearchType = "NCBI Gene locus fallback"
				}
				out[index].Rows = rows
				out[index].SearchType = "NCBI Gene locus fallback"
				continue
			}
		}
		withoutLocus = append(withoutLocus, index)
	}
	sort.Ints(withoutLocus)
	for _, index := range withoutLocus {
		rows, err := recoverNCBIEmptyKeywordRows(ctx, w.source, selected, out[index].SearchTerm)
		if err != nil {
			return nil, err
		}
		out[index].Rows = rows
		out[index].SearchType = keywordRowsSearchType(rows, out[index].SearchTerm, false)
	}
	return out, nil
}

func recoverNCBIEmptyKeywordRows(ctx context.Context, src source.DataSource, selected model.SpeciesCandidate, term string) ([]model.KeywordResultRow, error) {
	recoverer, ok := src.(interface {
		RecoverEmptyKeywordRows(context.Context, model.SpeciesCandidate, string) ([]model.KeywordResultRow, error)
	})
	if !ok || strings.TrimSpace(term) == "" {
		return nil, nil
	}
	return recoverer.RecoverEmptyKeywordRows(ctx, selected, term)
}

func searchExactNCBIGeneLocus(ctx context.Context, src source.DataSource, selected model.SpeciesCandidate, locus string, wide bool, w *BlastWizard) ([]model.KeywordResultRow, error) {
	if searcher, ok := src.(interface {
		SearchKeywordRowsByGeneLocus(context.Context, model.SpeciesCandidate, string) ([]model.KeywordResultRow, error)
	}); ok {
		return searcher.SearchKeywordRowsByGeneLocus(ctx, selected, locus)
	}
	return w.searchKeywordRowsWithTimeout(ctx, selected, locus, wide)
}

func (w *BlastWizard) executeMainKeywordRows(ctx context.Context, selected model.SpeciesCandidate, keywords []string, manualLabels []string, manualGeneLoci []string, wide bool, autoIdentifyLabels bool, autoIdentifyGeneLoci bool, preloadedGroups []model.KeywordSearchGroup) error {
	queryStarted := time.Now()
	identifications := manualKeywordLabelIdentifications(manualLabels, len(keywords))
	groups := cloneKeywordSearchGroups(preloadedGroups)
	var err error
	if len(groups) == 0 {
		groups, err = w.searchMainKeywordGroupsWithProgress(ctx, selected, keywords, wide)
		if err != nil {
			return err
		}
		groups, err = w.applyNCBIReplacementChoicesWithProgress(ctx, selected, groups)
		if err != nil {
			return err
		}
	}
	if autoIdentifyLabels {
		identifications, err = w.autoIdentifyKeywordLabelsWithProgress(ctx, selected, groups)
		if err != nil {
			return err
		}
	}
	if len(manualGeneLoci) == len(keywords) {
		applyKeywordGeneLoci(groups, manualGeneLoci, "user input")
	}
	if autoIdentifyGeneLoci {
		if err := w.autoIdentifyNCBIKeywordGeneLociWithProgress(ctx, groups); err != nil {
			return err
		}
	}
	labelMode := "manual labels"
	if autoIdentifyLabels {
		labelMode = "auto-identify labels"
	}
	annotateKeywordLabelSources(groups, identifications, labelMode)
	if len(identifications) == len(keywords) {
		applyKeywordLabelIdentifications(groups, identifications)
		applyKeywordLabelMethod(groups, labelMode)
	}
	reportCtx := &keywordReportRunContext{
		Selected:     selected,
		QueryStarted: queryStarted,
		SearchEnded:  keywordGroupsSearchEndedAt(groups),
		LabelMode:    labelMode,
	}
	return w.reviewMainKeywordGroups(ctx, selected, groups, reportCtx)
}

func (w *BlastWizard) reviewMainKeywordGroups(ctx context.Context, selected model.SpeciesCandidate, groups []model.KeywordSearchGroup, reportCtx *keywordReportRunContext) error {
	totalRows := countKeywordRows(groups)
	if totalRows == 0 {
		w.postRunBackTarget = prompt.ErrBackToQueryInput
		return w.showInfo("Keyword results", fmt.Sprintf("No keyword results were found in %s.\n\nThese identifiers may belong to a different species or may not exist in this proteome.", selected.DisplayLabel()), prompt.ErrBackToQueryInput)
	}
	w.lastKeywordGroups = cloneKeywordSearchGroups(groups)
	w.lastKeywordSpecies = selected
	if reportCtx != nil {
		copied := *reportCtx
		w.lastKeywordReport = &copied
	}
	if w.prompt != nil {
		w.prompt.QueueKeywordResultTableCue()
	}
	for {
		if reportCtx != nil && reportCtx.ReviewStarted.IsZero() {
			reportCtx.ReviewStarted = time.Now()
			w.lastKeywordReport = &keywordReportRunContext{
				Selected:      reportCtx.Selected,
				QueryStarted:  reportCtx.QueryStarted,
				SearchEnded:   reportCtx.SearchEnded,
				ReviewStarted: reportCtx.ReviewStarted,
				LabelMode:     reportCtx.LabelMode,
			}
		}
		selection, err := w.selectKeywordRows(groups)
		if err != nil {
			return err
		}
		if len(selection.Rows) == 0 {
			if err := w.showInfo("Keyword export", "No rows selected. Export will be skipped.", prompt.ErrBackToRowSelection); err != nil {
				if errors.Is(err, prompt.ErrBackToRowSelection) {
					continue
				}
				return err
			}
			continue
		}
		if selection.RunBlast {
			if err := w.runKeywordBlastMode(ctx, selected, groups, selection.Rows, reportCtx); err != nil {
				if errors.Is(err, prompt.ErrBackToRowSelection) {
					continue
				}
				return err
			}
			continue
		}
		if selection.CreateCanvas {
			if err := w.runKeywordRowsCanvasMode(ctx, selected, groups, selection.Rows, selection.SelectedByGroup); err != nil {
				if errors.Is(err, prompt.ErrBackToRowSelection) {
					continue
				}
				return err
			}
			continue
		}
		w.warmKeywordSequenceCache(ctx, selected, groups)
		w.postRunBackTarget = prompt.ErrBackToRowSelection
		if !selection.GenerateFile {
			continue
		}
		if err := w.prepareAndExportKeywordSelectionWithMask(ctx, selected, groups, selection.Rows, selection.Selected, ModeKeyword, reportCtx); err != nil {
			if errors.Is(err, prompt.ErrBackToRowSelection) {
				continue
			}
			return err
		}
	}
}

func (w *BlastWizard) runMainBlastAction(ctx context.Context, state tui.MainInterfaceState) error {
	state = tui.NormalizeMainInterfaceState(state)
	src, err := w.mainInterfaceDataSource(state.Blast.DatabaseID)
	if err != nil {
		return err
	}
	w.source = src
	w.pendingMode = ModeBlast
	w.prompt.SetDatabaseContext(databaseDisplayName(src.Name()))
	rows := tui.MainBlastRowsForExecution(state.Blast.Rows)
	if len(rows) == 0 {
		return w.showInfo("BLAST input", "BLAST input was empty. Please paste one or more queries.", prompt.ErrBackToQueryInput)
	}
	candidates, err := w.loadMainSpeciesCandidatesWithProgress(ctx, src, ModeBlast)
	if err != nil {
		return err
	}
	resolvedRows, speciesByRow, err := resolveMainBlastRowSpeciesFromCandidates(state.Blast, rows, candidates)
	if err != nil {
		return err
	}
	rows = resolvedRows
	selected := speciesByRow[0]
	_, rowIndexes := mainBlastRowsForWorkflow(state.Blast.Rows)
	var rawRecords []string
	for _, row := range rows {
		rawRecords = append(rawRecords, row.FASTA)
	}
	items, err := parseBlastQueryItems(strings.Join(rawRecords, "\n\n"))
	if err != nil {
		return err
	}
	if len(items) != len(rows) {
		return fmt.Errorf("BLAST content produced %d parsed queries from %d input rows; keep each FASTA or sequence as one row", len(items), len(rows))
	}
	for i := range items {
		if i < len(rows) && strings.TrimSpace(rows[i].SymbolName) != "" {
			setBlastQueryItemLabel(&items[i], rows[i].SymbolName)
		}
		if i < len(rows) && strings.TrimSpace(rows[i].GeneLocus) != "" {
			setBlastQueryItemGeneLocus(&items[i], rows[i].GeneLocus)
		}
	}
	prepared, err := w.resolveBlastQueryItems(ctx, items, candidates)
	if err != nil {
		return err
	}
	needsLabelAuto := mainBlastMissingSymbolIndexes(state.Blast.Rows, rowIndexes)
	if len(needsLabelAuto) > 0 {
		choice, err := w.confirmMainAutoIdentify("Symbol name", true, "Some BLAST rows have input but no Symbol name. Auto identify the blank Symbol name cells before running BLAST?", len(rows) <= 1)
		if err != nil {
			return err
		}
		switch choice {
		case mainAutoIdentifyClose:
			return prompt.ErrBackToQueryInput
		case mainAutoIdentifySkip:
		case mainAutoIdentifyAuto:
			prepared, err = w.autoIdentifyBlastLabelsWithProgress(ctx, selected, prepared)
			if err != nil {
				return err
			}
			mainApplyBlastSymbolIdentifications(&state, rowIndexes, needsLabelAuto, prepared)
			state.ActiveTab = "blast"
			return mainInterfaceStateUpdate{state: state}
		}
	}
	if allLabelsPresent(prepared) {
		prepared, err = w.supplementBlastAliasesWithProgress(ctx, selected, prepared)
		if err != nil {
			return err
		}
	}
	groups := make([]struct {
		species model.SpeciesCandidate
		items   []blastQueryItem
	}, 0)
	groupIndex := make(map[string]int)
	for i, item := range prepared {
		species := speciesByRow[i]
		key := mainInterfaceSpeciesKey(species)
		index, ok := groupIndex[key]
		if !ok {
			index = len(groups)
			groupIndex[key] = index
			groups = append(groups, struct {
				species model.SpeciesCandidate
				items   []blastQueryItem
			}{species: species})
		}
		groups[index].items = append(groups[index].items, item)
	}
	for _, group := range groups {
		requestConfig, configErr := w.mainBlastRequestConfig(ctx, group.species, state.Blast.ProgramID)
		if configErr != nil {
			return configErr
		}
		if err := w.executePreparedBlast(ctx, group.species, group.items, requestConfig); err != nil {
			return err
		}
	}
	return nil
}

func (w *BlastWizard) resolveMainBlastRowSpecies(ctx context.Context, src source.DataSource, state tui.MainBlastState, rows []tui.MainBlastRow) ([]tui.MainBlastRow, map[int]model.SpeciesCandidate, error) {
	candidates, err := w.loadMainSpeciesCandidatesWithProgress(ctx, src, ModeBlast)
	if err != nil {
		return nil, nil, err
	}
	return resolveMainBlastRowSpeciesFromCandidates(state, rows, candidates)
}

func resolveMainBlastRowSpeciesFromCandidates(state tui.MainBlastState, rows []tui.MainBlastRow, candidates []model.SpeciesCandidate) ([]tui.MainBlastRow, map[int]model.SpeciesCandidate, error) {
	byRow := make(map[int]model.SpeciesCandidate, len(rows))
	lastKey, lastLabel := state.FallbackSpeciesKey, state.FallbackSpeciesLabel
	for i := range rows {
		if state.SpeciesMode != "custom" || strings.TrimSpace(rows[i].SpeciesLabel) == "" {
			rows[i].SpeciesKey, rows[i].SpeciesLabel = lastKey, lastLabel
		}
		if strings.TrimSpace(rows[i].SpeciesKey) == "" && strings.TrimSpace(rows[i].SpeciesLabel) == "" {
			return nil, nil, fmt.Errorf("row %d has no species", i+1)
		}
		selected := model.SpeciesCandidate{JBrowseName: rows[i].SpeciesKey, GenomeLabel: rows[i].SpeciesLabel}
		for _, candidate := range candidates {
			if mainInterfaceSpeciesKey(candidate) == rows[i].SpeciesKey || strings.EqualFold(mainInterfaceSpeciesShortLabel(candidate), rows[i].SpeciesLabel) {
				selected = candidate
				break
			}
		}
		byRow[i] = selected
		lastKey, lastLabel = rows[i].SpeciesKey, rows[i].SpeciesLabel
	}
	return rows, byRow, nil
}

func (w *BlastWizard) mainBlastRequestConfig(ctx context.Context, selected model.SpeciesCandidate, program string) (blastRequestConfig, error) {
	switch src := w.source.(type) {
	case *lemna.Client:
		request := mainDefaultBlastRequest(selected)
		applyBlastProgram(&request, program)
		cap, err := w.detectLemnaBlastCapabilities(ctx, src, selected, "Preparing BLAST program selection")
		if err != nil {
			return blastRequestConfig{}, err
		}
		execChoice, err := w.chooseLemnaBlastExecution(cap, selected, program)
		if err != nil {
			return blastRequestConfig{}, err
		}
		if execChoice == "local" {
			request.Program = "local:" + request.Program
		}
		w.setBlastProgramContext(blastProgramPathLabel(request.Program))
		return blastRequestConfig{Request: request, Ready: true}, nil
	case *tair.Client:
		request := mainDefaultBlastRequest(selected)
		applyBlastProgram(&request, program)
		request.Program = "local:" + request.Program
		w.setBlastProgramContext(blastProgramPathLabel(request.Program))
		return blastRequestConfig{Request: request, Ready: true}, nil
	case *phytozome.Client:
		request := mainDefaultBlastRequest(selected)
		applyBlastProgram(&request, program)
		request.Program = "local:" + request.Program
		w.setBlastProgramContext(blastProgramPathLabel(request.Program))
		return blastRequestConfig{Request: request, Ready: true}, nil
	default:
		w.setBlastProgramContext("")
		return blastRequestConfig{}, nil
	}
}

func mainDefaultBlastRequest(selected model.SpeciesCandidate) model.BlastRequest {
	return model.BlastRequest{
		Species:          selected,
		SequenceKind:     model.SequenceDNA,
		TargetType:       "genome",
		Program:          "BLASTN",
		EValue:           "-1",
		ComparisonMatrix: "BLOSUM62",
		WordLength:       "default",
		AlignmentsToShow: 100,
		AllowGaps:        true,
		FilterQuery:      true,
	}
}

func setBlastQueryItemGeneLocus(item *blastQueryItem, locus string) {
	if item == nil {
		return
	}
	locus = strings.TrimSpace(locus)
	if locus == "" {
		return
	}
	if item.QuerySource == nil {
		item.QuerySource = &model.QuerySequenceSource{
			Sequence:  strings.TrimSpace(firstNonEmpty(item.Sequence, item.ProteinSequence, item.NucleotideSequence)),
			LabelName: strings.TrimSpace(item.LabelName),
		}
	}
	item.QuerySource.GeneID = locus
	item.QuerySource.TranscriptID = ""
	item.QuerySource.ProteinID = ""
	item.QuerySource.PreferredSequenceID = firstNonEmpty(item.QuerySource.PreferredSequenceID, locus)
}

func allBlastGeneLociPresent(items []blastQueryItem) bool {
	for _, item := range items {
		if strings.TrimSpace(blastQueryItemGeneLocus(item)) == "" {
			return false
		}
	}
	return true
}

func blastQueryItemGeneLocus(item blastQueryItem) string {
	if item.QuerySource != nil {
		return strings.TrimSpace(item.QuerySource.GeneID)
	}
	return ""
}

func (w *BlastWizard) autoIdentifyMainBlastGeneLociWithProgress(ctx context.Context, selected model.SpeciesCandidate, items []blastQueryItem) ([]blastQueryItem, error) {
	missing := mainBlastGeneLocusMissingIndexes(items)
	if len(missing) == 0 {
		return items, nil
	}
	run := func(taskCtx context.Context, update func(string)) ([]blastQueryItem, error) {
		return w.autoIdentifyMainBlastGeneLoci(mergeContexts(ctx, taskCtx), selected, items, safeTaskUpdate(update))
	}
	if w.suppressTaskModals {
		return run(ctx, nil)
	}
	return tui.RunTaskValueContext(tui.TaskPage{
		Path:        w.tuiPath("BLAST", "Gene locus"),
		Title:       "Auto identifying BLAST Gene locus",
		Description: "Reading source-species keyword metadata for BLAST query Gene locus values.",
		Initial:     "Auto identifying BLAST Gene locus values...",
		CancelError: prompt.ErrBackToQueryInput,
	}, run)
}

func (w *BlastWizard) autoIdentifyMainBlastGeneLoci(ctx context.Context, selected model.SpeciesCandidate, items []blastQueryItem, update func(string)) ([]blastQueryItem, error) {
	out := cloneBlastQueryItems(items)
	missing := mainBlastGeneLocusMissingIndexes(out)
	if len(missing) == 0 {
		return out, nil
	}
	lookupSource := phytozome.NewClient(w.httpClient)
	for done, idx := range missing {
		if idx < 0 || idx >= len(out) {
			continue
		}
		if update != nil {
			update(fmt.Sprintf("Finding BLAST Gene locus %d/%d...", done+1, len(missing)))
		}
		if locus := w.autoIdentifyMainBlastGeneLocus(ctx, lookupSource, selected, out[idx]); locus != "" {
			setBlastQueryItemGeneLocus(&out[idx], locus)
		}
	}
	if update != nil {
		update("BLAST Gene locus values are ready.")
	}
	return out, nil
}

func mainBlastGeneLocusMissingIndexes(items []blastQueryItem) []int {
	out := make([]int, 0, len(items))
	for i, item := range items {
		if strings.TrimSpace(blastQueryItemGeneLocus(item)) == "" {
			out = append(out, i)
		}
	}
	return out
}

func (w *BlastWizard) autoIdentifyMainBlastGeneLocus(ctx context.Context, lookupSource source.DataSource, selected model.SpeciesCandidate, item blastQueryItem) string {
	if locus := strings.TrimSpace(blastQueryItemGeneLocus(item)); locus != "" {
		return locus
	}
	if item.QuerySource != nil {
		if locus := mainBlastGeneLocusFromQuerySource(item.QuerySource); locus != "" {
			return locus
		}
	}
	for _, labelSpecies := range w.mainBlastGeneLocusLookupSpecies(ctx, lookupSource, selected, item) {
		rowsByTerm := w.fetchKeywordRowsByTerms(ctx, lookupSource, labelSpecies, blastLabelSearchTerms(item))
		for _, term := range blastLabelSearchTerms(item) {
			if locus := bestMainBlastGeneLocusFromKeywordRows(rowsByTerm[strings.ToLower(strings.TrimSpace(term))]); locus != "" {
				return locus
			}
		}
	}
	return ""
}

func (w *BlastWizard) mainBlastGeneLocusLookupSpecies(ctx context.Context, lookupSource source.DataSource, selected model.SpeciesCandidate, item blastQueryItem) []model.SpeciesCandidate {
	out := make([]model.SpeciesCandidate, 0, 2)
	add := func(candidate model.SpeciesCandidate) {
		if candidate == (model.SpeciesCandidate{}) {
			return
		}
		for _, existing := range out {
			if existing.ProteomeID == candidate.ProteomeID && strings.EqualFold(existing.JBrowseName, candidate.JBrowseName) {
				return
			}
		}
		out = append(out, candidate)
	}
	candidates, err := w.speciesCandidatesForSource(ctx, lookupSource, nil)
	if err != nil {
		add(selected)
		return out
	}
	if item.QuerySource != nil {
		if item.QuerySource.SourceJBrowseName != "" {
			if species, ok := findSpeciesCandidateByJBrowseName(candidates, item.QuerySource.SourceJBrowseName); ok {
				add(species)
				return out
			}
		}
		if item.QuerySource.SourceProteomeID > 0 {
			for _, candidate := range candidates {
				if candidate.ProteomeID == item.QuerySource.SourceProteomeID {
					add(candidate)
					return out
				}
			}
		}
		for _, value := range []string{item.QuerySource.SourceGenomeLabel, item.QuerySource.OrganismShort, item.QuerySource.Annotation} {
			if species, ok := matchPhytozomeSpeciesForFastaHeader(value, candidates); ok {
				add(species)
				return out
			}
		}
		if strings.EqualFold(strings.TrimSpace(item.QuerySource.SourceDatabase), "fasta") {
			if header, _ := splitFastaHeaderAndSequence(item.RawInput); header != "" {
				if species, ok := matchPhytozomeSpeciesForFastaHeader(header, candidates); ok {
					add(species)
					return out
				}
			}
		}
	}
	if _, ok := w.source.(*lemna.Client); ok {
		if species, ok := matchPhytozomeSpeciesForLemna(selected, candidates); ok {
			add(species)
			return out
		}
	}
	add(selected)
	return out
}

func mainBlastGeneLocusFromQuerySource(source *model.QuerySequenceSource) string {
	if source == nil {
		return ""
	}
	for _, value := range []string{
		source.GeneID,
		stripTranscriptDecorations(source.TranscriptID),
		stripTranscriptDecorations(source.ProteinID),
		stripTranscriptDecorations(source.PreferredSequenceID),
	} {
		if value = mainBlastGeneLocusCandidate(value); value != "" {
			return value
		}
	}
	return ""
}

func bestMainBlastGeneLocusFromKeywordRows(rows []model.KeywordResultRow) string {
	for _, row := range rows {
		if locus := firstNonEmpty(row.GeneLocus, stripTranscriptDecorations(row.GeneIdentifier), stripTranscriptDecorations(row.TranscriptID), stripTranscriptDecorations(row.ProteinID), row.SequenceID); locus != "" {
			return mainBlastGeneLocusCandidate(locus)
		}
	}
	return ""
}

func mainBlastGeneLocusCandidate(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if stripped := stripTranscriptDecorations(value); strings.TrimSpace(stripped) != "" {
		value = strings.TrimSpace(stripped)
	}
	if dot := strings.LastIndex(value, "."); dot > 0 && dot < len(value)-1 {
		suffix := value[dot+1:]
		allDigits := true
		for _, r := range suffix {
			if r < '0' || r > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			value = value[:dot]
		}
	}
	return strings.TrimSpace(value)
}

func (w *BlastWizard) confirmMainAutoIdentify(title string, needed bool, message string, allowSkip bool) (mainAutoIdentifyChoice, error) {
	if !needed {
		return mainAutoIdentifyNone, nil
	}
	actions := []tui.Action{{Value: string(mainAutoIdentifyClose), Label: tui.ButtonClose, Shortcut: tui.ShortcutBack}}
	if allowSkip {
		actions = append(actions, tui.Action{Value: string(mainAutoIdentifySkip), Label: tui.ButtonSkip, Shortcut: "S"})
	}
	result, err := tui.RunActionModalPage(tui.ActionModalPage{
		Path:         w.tuiPath("Main", "Auto identify"),
		Title:        title,
		Message:      message,
		Actions:      actions,
		ConfirmText:  tui.ButtonAuto,
		ConfirmValue: string(mainAutoIdentifyAuto),
	})
	if err != nil {
		return mainAutoIdentifyNone, err
	}
	switch mainAutoIdentifyChoice(result.Value) {
	case mainAutoIdentifyAuto, mainAutoIdentifySkip, mainAutoIdentifyClose:
		return mainAutoIdentifyChoice(result.Value), nil
	default:
		return mainAutoIdentifyClose, nil
	}
}

func (w *BlastWizard) confirmMainGeneLocusFallback(count int) (mainAutoIdentifyChoice, error) {
	if count <= 0 {
		return mainAutoIdentifyNone, nil
	}
	rowLabel := "row"
	if count != 1 {
		rowLabel = "rows"
	}
	result, err := tui.RunActionModalPage(tui.ActionModalPage{
		Path:         w.tuiPath("Main", "Gene locus fallback"),
		Title:        "Gene locus fallback",
		Message:      fmt.Sprintf("%d %s have an empty or ~ Search term but a Gene locus value. Use Gene locus to search those rows?", count, rowLabel),
		Actions:      []tui.Action{{Value: string(mainAutoIdentifyClose), Label: tui.ButtonClose, Shortcut: tui.ShortcutBack}},
		ConfirmText:  "Use Gene locus",
		ConfirmValue: string(mainAutoIdentifyAuto),
	})
	if err != nil {
		return mainAutoIdentifyNone, err
	}
	if mainAutoIdentifyChoice(result.Value) == mainAutoIdentifyAuto {
		return mainAutoIdentifyAuto, nil
	}
	return mainAutoIdentifyClose, nil
}

func (w *BlastWizard) confirmMainGeneLocusAfterSearchMiss(count int) (mainAutoIdentifyChoice, error) {
	if count <= 0 {
		return mainAutoIdentifySkip, nil
	}
	rowLabel := "row"
	if count != 1 {
		rowLabel = "rows"
	}
	result, err := tui.RunActionModalPage(tui.ActionModalPage{
		Path:         w.tuiPath("Main", "Gene locus fallback"),
		Title:        "Gene locus fallback",
		Message:      fmt.Sprintf("The complete Search term returned no result for %d %s that also have a Gene locus. Try the Gene locus before identifier recovery?", count, rowLabel),
		Actions:      []tui.Action{{Value: string(mainAutoIdentifySkip), Label: tui.ButtonNo}},
		ConfirmText:  "Use Gene locus",
		ConfirmValue: string(mainAutoIdentifyAuto),
	})
	if err != nil {
		return mainAutoIdentifyNone, err
	}
	if mainAutoIdentifyChoice(result.Value) == mainAutoIdentifyAuto {
		return mainAutoIdentifyAuto, nil
	}
	return mainAutoIdentifySkip, nil
}

func mainKeywordRowsForWorkflow(rows []tui.MainKeywordRow) ([]tui.MainKeywordRow, []int) {
	out := make([]tui.MainKeywordRow, 0, len(rows))
	indexes := make([]int, 0, len(rows))
	for i, row := range rows {
		normalized := tui.MainKeywordRowsForExecution([]tui.MainKeywordRow{row})
		if len(normalized) == 0 {
			continue
		}
		out = append(out, normalized[0])
		indexes = append(indexes, i)
	}
	return out, indexes
}

func mainBlastRowsForWorkflow(rows []tui.MainBlastRow) ([]tui.MainBlastRow, []int) {
	out := make([]tui.MainBlastRow, 0, len(rows))
	indexes := make([]int, 0, len(rows))
	for i, row := range rows {
		normalized := tui.MainBlastRowsForExecution([]tui.MainBlastRow{row})
		if len(normalized) == 0 {
			continue
		}
		out = append(out, normalized[0])
		indexes = append(indexes, i)
	}
	return out, indexes
}

func mainKeywordMissingSymbolIndexes(rows []tui.MainKeywordRow, workflowIndexes []int) []int {
	out := make([]int, 0, len(workflowIndexes))
	for workflowIndex, rowIndex := range workflowIndexes {
		if rowIndex < 0 || rowIndex >= len(rows) {
			continue
		}
		row := rows[rowIndex]
		if strings.TrimSpace(row.SearchTerm) == "" {
			continue
		}
		if mainEditableCellIsBlank(row.SymbolName) {
			out = append(out, workflowIndex)
		}
	}
	return out
}

func mainKeywordGeneLocusFallbackIndexes(rows []tui.MainKeywordRow) []int {
	out := make([]int, 0, len(rows))
	for i, row := range rows {
		if strings.TrimSpace(row.SearchTerm) == "" && strings.TrimSpace(row.GeneLocus) != "" {
			out = append(out, i)
		}
	}
	return out
}

func mainKeywordMissingGeneLocusIndexes(rows []tui.MainKeywordRow, workflowIndexes []int) []int {
	out := make([]int, 0, len(workflowIndexes))
	for workflowIndex, rowIndex := range workflowIndexes {
		if rowIndex < 0 || rowIndex >= len(rows) {
			continue
		}
		row := rows[rowIndex]
		if strings.TrimSpace(row.SearchTerm) == "" {
			continue
		}
		if mainEditableCellIsBlank(row.GeneLocus) {
			out = append(out, workflowIndex)
		}
	}
	return out
}

func mainBlastMissingSymbolIndexes(rows []tui.MainBlastRow, workflowIndexes []int) []int {
	out := make([]int, 0, len(workflowIndexes))
	for workflowIndex, rowIndex := range workflowIndexes {
		if rowIndex < 0 || rowIndex >= len(rows) {
			continue
		}
		row := rows[rowIndex]
		if strings.TrimSpace(row.FASTA) == "" {
			continue
		}
		if mainEditableCellIsBlank(row.SymbolName) {
			out = append(out, workflowIndex)
		}
	}
	return out
}

func mainEditableCellIsBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func mainApplyKeywordSymbolIdentifications(state *tui.MainInterfaceState, workflowIndexes []int, missingWorkflowIndexes []int, identifications []keywordLabelIdentification) {
	if state == nil {
		return
	}
	for _, workflowIndex := range missingWorkflowIndexes {
		if workflowIndex < 0 || workflowIndex >= len(workflowIndexes) || workflowIndex >= len(identifications) {
			continue
		}
		rowIndex := workflowIndexes[workflowIndex]
		if rowIndex < 0 || rowIndex >= len(state.Keyword.Rows) || !mainEditableCellIsBlank(state.Keyword.Rows[rowIndex].SymbolName) {
			continue
		}
		label := ""
		if len(identifications[workflowIndex].Aliases) > 0 {
			label = strings.TrimSpace(identifications[workflowIndex].Aliases[0])
		}
		if label == "" {
			label = "~~"
		}
		state.Keyword.Rows[rowIndex].SymbolName = label
		state.Keyword.Rows[rowIndex].Aliases = append([]string(nil), identifications[workflowIndex].Aliases...)
	}
}

func mainApplyKeywordGeneLoci(state *tui.MainInterfaceState, workflowIndexes []int, missingWorkflowIndexes []int, groups []model.KeywordSearchGroup) {
	if state == nil {
		return
	}
	for _, workflowIndex := range missingWorkflowIndexes {
		if workflowIndex < 0 || workflowIndex >= len(workflowIndexes) || workflowIndex >= len(groups) {
			continue
		}
		rowIndex := workflowIndexes[workflowIndex]
		if rowIndex < 0 || rowIndex >= len(state.Keyword.Rows) || !mainEditableCellIsBlank(state.Keyword.Rows[rowIndex].GeneLocus) {
			continue
		}
		locus := ""
		for _, row := range groups[workflowIndex].Rows {
			if locus = strings.TrimSpace(row.GeneLocus); locus != "" {
				break
			}
		}
		if locus == "" {
			locus = "~~"
		}
		state.Keyword.Rows[rowIndex].GeneLocus = locus
	}
}

func mainApplyBlastSymbolIdentifications(state *tui.MainInterfaceState, workflowIndexes []int, missingWorkflowIndexes []int, items []blastQueryItem) {
	if state == nil {
		return
	}
	for _, workflowIndex := range missingWorkflowIndexes {
		if workflowIndex < 0 || workflowIndex >= len(workflowIndexes) || workflowIndex >= len(items) {
			continue
		}
		rowIndex := workflowIndexes[workflowIndex]
		if rowIndex < 0 || rowIndex >= len(state.Blast.Rows) || !mainEditableCellIsBlank(state.Blast.Rows[rowIndex].SymbolName) {
			continue
		}
		label := strings.TrimSpace(items[workflowIndex].LabelName)
		if label == "" {
			label = strings.TrimSpace(preferredStoredQuerySourceAlias(items[workflowIndex].QuerySource))
		}
		if label == "" {
			label = "~~"
		}
		state.Blast.Rows[rowIndex].SymbolName = label
		aliases := storedQuerySourceAliases(items[workflowIndex].QuerySource)
		aliases = append(aliases, items[workflowIndex].LabelName)
		state.Blast.Rows[rowIndex].Aliases = uniqueStrings(aliases)
	}
}

func (w *BlastWizard) mainInterfaceSelectedSpecies(ctx context.Context, src source.DataSource, mode QueryMode, key string, label string, searchTypeID string) (model.SpeciesCandidate, error) {
	if _, ok := src.(*ncbi.Client); ok && mode == ModeKeyword {
		return ncbi.SyntheticSpeciesCandidate(searchTypeID), nil
	}
	if strings.EqualFold(src.Name(), "cyp") && mode == ModeKeyword {
		return model.SpeciesCandidate{JBrowseName: "all", GenomeLabel: "All CYP species"}, nil
	}
	candidates, err := w.loadMainSpeciesCandidatesWithProgress(ctx, src, mode)
	if err != nil {
		return model.SpeciesCandidate{}, err
	}
	key = strings.TrimSpace(key)
	if key != "" {
		for _, candidate := range candidates {
			if mainInterfaceSpeciesKey(candidate) == key {
				return candidate, nil
			}
		}
	}
	label = strings.TrimSpace(label)
	if label != "" {
		for _, candidate := range candidates {
			if strings.EqualFold(candidate.DisplayLabel(), label) || strings.EqualFold(mainInterfaceSpeciesShortLabel(candidate), label) {
				return candidate, nil
			}
		}
	}
	return model.SpeciesCandidate{}, fmt.Errorf("species is not set for %s %s", databaseDisplayName(src.Name()), mode)
}

func mainInterfaceSpeciesKey(candidate model.SpeciesCandidate) string {
	return strings.Join([]string{
		strings.TrimSpace(candidate.JBrowseName),
		strings.TrimSpace(candidate.GenomeLabel),
		fmt.Sprint(candidate.ProteomeID),
		strings.TrimSpace(candidate.ReleaseDate),
	}, "\x00")
}

func mainInterfaceSpeciesShortLabel(candidate model.SpeciesCandidate) string {
	return firstNonEmpty(
		strings.TrimSpace(candidate.GenomeLabel),
		strings.TrimSpace(candidate.SearchAlias),
		strings.TrimSpace(candidate.JBrowseName),
		candidate.DisplayLabel(),
	)
}

func mainInterfaceSpeciesDescription(candidate model.SpeciesCandidate) string {
	parts := []string{}
	if value := strings.TrimSpace(candidate.JBrowseName); value != "" {
		parts = append(parts, value)
	}
	if candidate.ProteomeID > 0 {
		parts = append(parts, fmt.Sprintf("target %d", candidate.ProteomeID))
	}
	if value := strings.TrimSpace(candidate.CommonName); value != "" {
		parts = append(parts, value)
	}
	if value := strings.TrimSpace(candidate.ReleaseDate); value != "" {
		parts = append(parts, value)
	}
	if candidate.IsOfficial {
		parts = append(parts, "official")
	}
	return strings.Join(parts, " | ")
}

func mainInterfaceSpeciesSearchText(candidate model.SpeciesCandidate) string {
	return strings.Join([]string{
		candidate.DisplayLabel(),
		candidate.SearchText(),
		strings.TrimSpace(candidate.LabelName),
		strings.TrimSpace(candidate.PhgoAliases),
		fmt.Sprint(candidate.ProteomeID),
	}, " ")
}

func (w *BlastWizard) mainInterfaceDataSource(database string) (source.DataSource, error) {
	switch strings.ToLower(strings.TrimSpace(database)) {
	case "phytozome":
		return phytozome.NewClient(w.httpClient), nil
	case "lemna":
		return lemna.NewClient(w.httpClient), nil
	case "cyp":
		return cyp.NewClient(w.httpClient), nil
	case "tair":
		return tair.NewClient(w.httpClient), nil
	case "ncbi":
		return ncbi.NewClient(w.httpClient), nil
	default:
		return nil, fmt.Errorf("unsupported database %q", database)
	}
}
