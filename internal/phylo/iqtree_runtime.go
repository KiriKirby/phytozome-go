package phylo

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	iqtreemanager "github.com/KiriKirby/phytozome-go/internal/iqtree"
)

type IQTreeRuntime struct {
	Executable string
}

type IQTreeRuntimeRequest struct {
	SchemaVersion int           `json:"schema_version"`
	SessionID     string        `json:"session_id"`
	RunID         string        `json:"run_id"`
	CreatedAt     time.Time     `json:"created_at"`
	Alignment     string        `json:"alignment_program"`
	Inference     string        `json:"inference_program"`
	Executable    string        `json:"executable"`
	Arguments     []string      `json:"arguments"`
	Settings      TreeSettings  `json:"settings"`
	Records       []InputRecord `json:"records"`
	Artifacts     RuntimePaths  `json:"artifacts"`
}

type IQTreeRuntimeResponse struct {
	SchemaVersion int          `json:"schema_version"`
	Runtime       string       `json:"runtime"`
	Version       string       `json:"version"`
	CompletedAt   time.Time    `json:"completed_at"`
	SelectedModel string       `json:"selected_model,omitempty"`
	Command       []string     `json:"command"`
	Artifacts     RuntimePaths `json:"artifacts"`
	ReportPath    string       `json:"report_path,omitempty"`
	LogPath       string       `json:"log_path,omitempty"`
	ErrorText     string       `json:"error_text,omitempty"`
}

func (IQTreeRuntime) Name() string { return "iqtree3" }

func (r IQTreeRuntime) Run(ctx context.Context, plan RunPlan) (RunResult, error) {
	if strings.TrimSpace(plan.BaseDir) == "" {
		return RunResult{}, fmt.Errorf("tree artifact directory is empty")
	}
	absBase, err := filepath.Abs(filepath.Clean(plan.BaseDir))
	if err != nil {
		return RunResult{}, err
	}
	plan.BaseDir = absBase
	if reused, err := ReuseRunPlanArtifacts(plan); err != nil {
		return RunResult{}, err
	} else if reused.Reused {
		return reused, nil
	}
	if err := os.MkdirAll(plan.BaseDir, 0o755); err != nil {
		return RunResult{}, err
	}

	// IQ-TREE consumes an alignment. PHgo deliberately keeps its existing MEGA
	// alignment behavior, then hands the stable-ID aligned FASTA to IQ-TREE.
	megaSettings := plan.Settings
	megaSettings.InferenceProgram = InferenceProgramMega
	megaSettings.TreeMethod = TreeNeighborJoining
	megaSettings.TreeParams = DefaultParamsForTree(TreeNeighborJoining)
	megaDir := filepath.Join(plan.BaseDir, "mega-alignment")
	megaPlan, err := BuildRunPlan(plan.SessionID, plan.RunID+"-align", megaDir, megaSettings, plan.Kind, plan.Records, plan.Metadata, "", "", plan.UpdatedAt)
	if err != nil {
		return RunResult{}, err
	}
	megaResult, err := (MegaPHGORuntime{AlignmentOnly: true}).Run(ctx, megaPlan)
	if err != nil {
		return RunResult{Plan: plan, ArtifactDir: plan.BaseDir, ErrorText: err.Error(), SkippedRecords: megaResult.SkippedRecords}, fmt.Errorf("MEGA alignment stage: %w", err)
	}
	aligned := strings.TrimSpace(megaResult.Plan.AlignedFASTA)
	if aligned == "" {
		return RunResult{}, fmt.Errorf("MEGA alignment stage returned no aligned FASTA")
	}
	alignedPath := filepath.Join(plan.BaseDir, "aligned.fasta")
	if err := os.WriteFile(alignedPath, []byte(aligned+"\n"), 0o644); err != nil {
		return RunResult{}, err
	}

	executable := strings.TrimSpace(r.Executable)
	if executable == "" {
		var found bool
		executable, found, err = iqtreemanager.ManagedExecutable()
		if err != nil {
			return RunResult{}, err
		}
		if !found {
			return RunResult{}, fmt.Errorf("IQ-TREE 3 is not installed; select IQ-TREE 3 again and approve the official release download")
		}
	}
	version, err := iqtreemanager.ProbeVersion(ctx, executable)
	if err != nil {
		return RunResult{}, err
	}
	prefix := filepath.Join(plan.BaseDir, "iqtree-result")
	args, err := BuildIQTreeArgs(plan.Settings.TreeParams, alignedPath, prefix)
	if err != nil {
		return RunResult{}, err
	}
	request := IQTreeRuntimeRequest{
		SchemaVersion: 1, SessionID: plan.SessionID, RunID: plan.RunID, CreatedAt: plan.UpdatedAt,
		Alignment: "MEGA 12.1 PHgo runtime", Inference: "IQ-TREE " + version,
		Executable: executable, Arguments: append([]string(nil), args...), Settings: plan.Settings,
		Records: append([]InputRecord(nil), plan.Records...), Artifacts: RuntimePaths{
			BaseDir: plan.BaseDir, InputFASTA: filepath.Join(plan.BaseDir, "input.fasta"), MetadataJSON: filepath.Join(plan.BaseDir, "input.meta.json"),
			AlignedFASTA: alignedPath, Newick: filepath.Join(plan.BaseDir, "tree.nwk"), Summary: filepath.Join(plan.BaseDir, "runtime-summary.txt"), RuntimeLog: prefix + ".log",
		},
	}
	requestJSON, _ := json.MarshalIndent(request, "", "  ")
	if err := os.WriteFile(filepath.Join(plan.BaseDir, RuntimeRequestFile), append(requestJSON, '\n'), 0o644); err != nil {
		return RunResult{}, err
	}
	stdoutPath := filepath.Join(plan.BaseDir, "iqtree.stdout.txt")
	stderrPath := filepath.Join(plan.BaseDir, "iqtree.stderr.txt")
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Dir = plan.BaseDir
	stdout, err := os.OpenFile(stdoutPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return RunResult{}, err
	}
	stderr, err := os.OpenFile(stderrPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		stdout.Close()
		return RunResult{}, err
	}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	runErr := cmd.Run()
	stdout.Close()
	stderr.Close()
	if ctx.Err() != nil {
		return RunResult{Plan: plan, ArtifactDir: plan.BaseDir, StdoutPath: stdoutPath, StderrPath: stderrPath, ErrorText: ctx.Err().Error()}, ctx.Err()
	}

	newickPath := prefix + ".treefile"
	if _, statErr := os.Stat(newickPath); statErr != nil {
		matches, _ := filepath.Glob(prefix + "*.treefile")
		sort.Strings(matches)
		if len(matches) > 0 {
			newickPath = matches[0]
		}
	}
	newickData, readErr := os.ReadFile(newickPath)
	if readErr != nil {
		errorText := iqtreeErrorText(stderrPath, prefix+".log", runErr)
		response := IQTreeRuntimeResponse{SchemaVersion: 1, Runtime: "iqtree3", Version: version, CompletedAt: time.Now(), Command: append([]string{executable}, args...), Artifacts: request.Artifacts, ErrorText: errorText}
		responseJSON, _ := json.MarshalIndent(response, "", "  ")
		_ = os.WriteFile(filepath.Join(plan.BaseDir, RuntimeResponseFile), append(responseJSON, '\n'), 0o644)
		if runErr != nil {
			return RunResult{Plan: plan, ArtifactDir: plan.BaseDir, StdoutPath: stdoutPath, StderrPath: stderrPath, ErrorText: errorText}, fmt.Errorf("IQ-TREE 3: %s", errorText)
		}
		return RunResult{}, fmt.Errorf("IQ-TREE 3 did not produce a treefile: %w", readErr)
	}
	newick := strings.TrimSpace(string(newickData))
	reportPath := prefix + ".iqtree"
	logPath := prefix + ".log"
	reportText := readTextBestEffort(reportPath)
	logText := readTextBestEffort(logPath)
	stdoutText := readTextBestEffort(stdoutPath)
	stderrText := readTextBestEffort(stderrPath)
	selectedModel := parseIQTreeSelectedModel(reportText + "\n" + logText)
	decisionSummary := buildIQTreeDecisionSummary(plan, selectedModel, reportText+"\n"+logText)
	response := IQTreeRuntimeResponse{
		SchemaVersion: 1, Runtime: "iqtree3", Version: version, CompletedAt: time.Now(), SelectedModel: selectedModel,
		Command: append([]string{executable}, args...), Artifacts: request.Artifacts, ReportPath: reportPath, LogPath: logPath,
	}
	responseJSON, _ := json.MarshalIndent(response, "", "  ")
	finalPlan, err := BuildRunPlan(plan.SessionID, plan.RunID, plan.BaseDir, plan.Settings, plan.Kind, plan.Records, plan.Metadata, aligned, newick, time.Now())
	if err != nil {
		return RunResult{}, err
	}
	finalPlan.RuntimeRequest = string(requestJSON)
	finalPlan.RuntimeResponse = string(responseJSON)
	extra := []AnalysisDetailGroup{
		decisionSummary,
		{Title: "Alignment stage", Entries: []AnalysisDetailEntry{{Name: "Program", Value: "MEGA 12.1 PHgo runtime"}, {Name: "Complete MEGA request", Value: megaResult.Plan.RuntimeRequest}, {Name: "Complete MEGA response", Value: megaResult.Plan.RuntimeResponse}}},
		{Title: "IQ-TREE model selection", Entries: []AnalysisDetailEntry{{Name: "Selected model", Value: selectedModel}, {Name: "Full .iqtree report", Value: reportText}}},
		{Title: "IQ-TREE execution log", Entries: []AnalysisDetailEntry{{Name: "Full log", Value: logText}, {Name: "Standard output", Value: stdoutText}, {Name: "Standard error", Value: stderrText}}},
	}
	finalPlan.Metadata.AnalysisDetails = BuildAnalysisDetails(finalPlan, "IQ-TREE 3", version, append([]string{executable}, args...), extra)
	summary := AnalysisDetailsPlainText(finalPlan.Metadata.AnalysisDetails)
	_ = os.WriteFile(filepath.Join(plan.BaseDir, "runtime-summary.txt"), []byte(summary+"\n"), 0o644)
	if err := finalPlan.ToArtifactSet().Write(); err != nil {
		return RunResult{}, err
	}
	errorText := ""
	if runErr != nil {
		errorText = iqtreeErrorText(stderrPath, logPath, runErr)
	}
	return RunResult{Plan: finalPlan, ArtifactDir: finalPlan.BaseDir, StdoutPath: stdoutPath, StderrPath: stderrPath, SummaryPath: filepath.Join(plan.BaseDir, "runtime-summary.txt"), SelectedNewick: newickPath, ErrorText: errorText}, runErr
}

func buildIQTreeDecisionSummary(plan RunPlan, selectedModel string, reportText string) AnalysisDetailGroup {
	params := plan.Settings.TreeParams
	modelMode := strings.TrimSpace(params["iqtree.model"])
	if modelMode == "" {
		modelMode = "MFP"
	}
	criterion := parseIQTreeSelectionCriterion(reportText)
	if criterion == "" {
		criterion = strings.TrimSpace(params["iqtree.merit"])
	}
	if criterion == "" {
		criterion = "BIC"
	}
	sequenceMode := strings.TrimSpace(params["iqtree.seqtype"])
	if sequenceMode == "" {
		sequenceMode = "AUTO"
	}
	inputKind := strings.TrimSpace(string(plan.Kind))
	if inputKind == "" {
		inputKind = "aligned input"
	}
	modelDecision := "Fixed model supplied to IQ-TREE"
	modelStep := "Use configured model " + modelMode
	if strings.HasPrefix(strings.ToUpper(modelMode), "MF") || strings.Contains(strings.ToUpper(modelMode), "TEST") {
		modelDecision = "Automatic ModelFinder comparison using " + criterion
		modelStep = "ModelFinder compares candidate models (" + criterion + ")"
	}
	searchMode := "Standard IQ-TREE maximum-likelihood search"
	if strings.EqualFold(strings.TrimSpace(params["iqtree.fast"]), "On") {
		searchMode = "FastTree-like IQ-TREE maximum-likelihood search (--fast)"
	}
	flow := strings.Join([]string{
		"MEGA alignment",
		"IQ-TREE sequence type " + sequenceMode + " → " + inputKind,
		modelStep,
		"Final model " + strings.TrimSpace(selectedModel),
		searchMode,
		"Final tree",
	}, " → ")
	return AnalysisDetailGroup{Title: "Inference decision summary", Entries: []AnalysisDetailEntry{
		{Name: "Decision flow", Value: flow},
		{Name: "Final selected model", Value: strings.TrimSpace(selectedModel)},
		{Name: "Model selection", Value: modelDecision},
		{Name: "Sequence-type handling", Value: sequenceMode + " → " + inputKind},
		{Name: "Inference algorithm", Value: "Maximum likelihood (ML)"},
		{Name: "Tree search", Value: searchMode},
	}}
}

func BuildIQTreeArgs(params map[string]string, alignedPath string, prefix string) ([]string, error) {
	args := []string{"-s", alignedPath, "--prefix", prefix}
	managed := map[string]bool{"iqtree.threads": true, "iqtree.threads_max": true, "iqtree.model_custom": true, "iqtree.starting_tree_file": true}
	for _, option := range IQTreeOptions() {
		if option.ID == "iqtree.extra_args" || managed[option.ID] {
			continue
		}
		value := strings.TrimSpace(params[option.ID])
		if option.ID == "iqtree.model" && strings.EqualFold(value, "CUSTOM") {
			value = strings.TrimSpace(params["iqtree.model_custom"])
			if value == "" {
				return nil, fmt.Errorf("CUSTOM model requires a model expression, for example JTT+F+G4")
			}
		}
		if option.ID == "iqtree.starting_tree" && strings.EqualFold(value, "FILE") {
			value = strings.TrimSpace(params["iqtree.starting_tree_file"])
			if value == "" {
				return nil, fmt.Errorf("starting tree FILE mode requires an existing tree file")
			}
		}
		if value == "" || strings.EqualFold(value, "Off") || (option.ID == "iqtree.seqtype" && strings.EqualFold(value, "AUTO")) {
			continue
		}
		// Defaults displayed in the UI mirror IQ-TREE's own defaults. Do not
		// force them onto unrelated modes (for example --dating LSD without
		// --date). MFP and the reproducible seed are intentional PHgo defaults.
		if !option.AlwaysEmit && value == option.Default {
			continue
		}
		if option.ID == "iqtree.no_outfiles" && strings.EqualFold(value, "On") {
			return nil, fmt.Errorf("--no-outfiles is incompatible with PHgo because the viewer requires IQ-TREE's .treefile")
		}
		if option.ID == "iqtree.starting_tree" && !strings.EqualFold(value, "PARS") && !strings.EqualFold(value, "RAND") {
			info, err := os.Stat(value)
			if err != nil || info.IsDir() {
				return nil, fmt.Errorf("starting tree must be PARS, RAND, or an existing tree file: %q", value)
			}
		}
		args = append(args, option.Flag)
		if option.RequiresValue {
			args = append(args, value)
		}
	}
	threads := strings.TrimSpace(params["iqtree.threads"])
	if threads == "" {
		threads = "AUTO"
	}
	args = append(args, "-T", threads)
	if strings.EqualFold(threads, "AUTO") {
		if maxThreads := strings.TrimSpace(params["iqtree.threads_max"]); maxThreads != "" {
			args = append(args, "--threads-max", maxThreads)
		}
	}
	if !strings.EqualFold(strings.TrimSpace(params["iqtree.redo_tree"]), "On") && !strings.EqualFold(strings.TrimSpace(params["iqtree.undo"]), "On") {
		args = append(args, "--redo")
	}
	extra, err := splitCommandLine(params["iqtree.extra_args"])
	if err != nil {
		return nil, err
	}
	if err := rejectManagedIQTreeArgs(extra); err != nil {
		return nil, err
	}
	args = append(args, extra...)
	return args, nil
}

func rejectManagedIQTreeArgs(args []string) error {
	managed := map[string]bool{
		"-s": true, "--aln": true, "--msa": true,
		"--prefix": true, "-pre": true,
		"-T": true, "-nt": true, "--threads": true, "--threads-max": true, "-ntmax": true,
		"--redo": true, "-redo": true,
		"--no-outfiles": true, "--no-treefile": true, "--delete-output": true,
	}
	incompatibleModes := map[string]bool{
		"--alisim": true, "--gentrius": true,
		"--con-tree": true, "--con-net": true, "--support": true,
		"--tree-dist": true, "--tree-dist-all": true, "--tree-dist2": true,
		"-r": true, "--rand": true,
	}
	for _, arg := range args {
		name := strings.SplitN(strings.TrimSpace(arg), "=", 2)[0]
		if managed[name] {
			return fmt.Errorf("additional IQ-TREE arguments may not override PHgo-managed option %s", name)
		}
		if incompatibleModes[name] {
			return fmt.Errorf("additional IQ-TREE argument %s selects a separate non-inference workflow and cannot produce PHgo's required tree artifact", name)
		}
	}
	return nil
}

func splitCommandLine(value string) ([]string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	var args []string
	var current strings.Builder
	var quote rune
	flush := func() {
		if current.Len() > 0 {
			args = append(args, current.String())
			current.Reset()
		}
	}
	runes := []rune(value)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\\' && quote != '\'' {
			if i+1 < len(runes) {
				next := runes[i+1]
				if next == '\\' || next == '"' || (quote == 0 && (next == '\'' || unicode.IsSpace(next))) {
					current.WriteRune(next)
					i++
					continue
				}
			}
			current.WriteRune(r)
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				current.WriteRune(r)
			}
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			continue
		}
		if unicode.IsSpace(r) {
			flush()
			continue
		}
		current.WriteRune(r)
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote in additional IQ-TREE arguments")
	}
	flush()
	return args, nil
}

func parseIQTreeSelectedModel(text string) string {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		if strings.Contains(lower, "best-fit model") || strings.Contains(lower, "best fit model") {
			if index := strings.LastIndex(trimmed, ":"); index >= 0 && index+1 < len(trimmed) {
				model := strings.TrimSpace(trimmed[index+1:])
				if chosen := strings.Index(strings.ToLower(model), " chosen according"); chosen > 0 {
					model = strings.TrimSpace(model[:chosen])
				}
				return model
			}
		}
	}
	return "IQ-TREE report did not expose a single selected-model line"
}

func parseIQTreeSelectionCriterion(text string) string {
	for _, line := range strings.Split(text, "\n") {
		lower := strings.ToLower(strings.TrimSpace(line))
		marker := "chosen according to "
		if index := strings.Index(lower, marker); index >= 0 {
			value := strings.Trim(strings.TrimSpace(line[index+len(marker):]), ".;:()[]")
			if fields := strings.Fields(value); len(fields) > 0 {
				return fields[0]
			}
		}
	}
	return ""
}

func iqtreeErrorText(stderrPath string, logPath string, runErr error) string {
	parts := []string{readTextBestEffort(stderrPath), readTextBestEffort(logPath)}
	if runErr != nil {
		parts = append(parts, runErr.Error())
	}
	for _, part := range parts {
		if strings.TrimSpace(part) != "" {
			return strings.TrimSpace(part)
		}
	}
	return "IQ-TREE 3 did not report additional error text"
}
