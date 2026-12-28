package phylo

import (
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestIQTreeOptionCatalogIsCompleteAndStable(t *testing.T) {
	options := IQTreeOptions()
	if len(options) < 120 {
		t.Fatalf("IQ-TREE option count = %d, want at least 120 audited options", len(options))
	}
	seen := map[string]bool{}
	for _, option := range options {
		if strings.TrimSpace(option.ID) == "" || strings.TrimSpace(option.Group) == "" {
			t.Fatalf("incomplete IQ-TREE option: %#v", option)
		}
		if seen[option.ID] {
			t.Fatalf("duplicate IQ-TREE option ID %q", option.ID)
		}
		seen[option.ID] = true
	}
	for _, required := range []string{"iqtree.model", "iqtree.threads", "iqtree.ufboot", "iqtree.merit", "iqtree.extra_args"} {
		if !seen[required] {
			t.Fatalf("missing IQ-TREE option %q", required)
		}
	}
}

func TestIQTreeMethodMakesMaximumLikelihoodExplicit(t *testing.T) {
	definition := IQTreeMethodDefinition(SequenceProtein)
	if !strings.Contains(strings.ToLower(definition.Label), "maximum likelihood") {
		t.Fatalf("IQ-TREE method label does not identify its inference algorithm: %q", definition.Label)
	}
	groups := IQTreeParameterGroups(SequenceProtein)
	if len(groups) == 0 || len(groups[0].Parameters) == 0 {
		t.Fatal("IQ-TREE core parameter group is empty")
	}
	algorithm := groups[0].Parameters[0]
	if algorithm.ID != "iqtree.inference_algorithm" || !algorithm.ReadOnly || !strings.Contains(strings.ToLower(algorithm.Default), "maximum likelihood") {
		t.Fatalf("IQ-TREE inference algorithm description is missing or editable: %#v", algorithm)
	}
}

func TestIQTreeModelIsPicklistWithFixedAndCustomChoices(t *testing.T) {
	option, ok := IQTreeOptionByID("iqtree.model")
	if !ok {
		t.Fatal("missing IQ-TREE model option")
	}
	joined := "|" + strings.Join(option.Options, "|") + "|"
	for _, expected := range []string{"MFP", "JTT", "LG", "GTR", "CUSTOM"} {
		if !strings.Contains(joined, "|"+expected+"|") {
			t.Fatalf("model choices %q do not contain %q", joined, expected)
		}
	}
}

func TestIQTreeFiniteChoiceParametersArePicklists(t *testing.T) {
	for _, id := range []string{"iqtree.seqtype", "iqtree.starting_tree", "iqtree.threads", "iqtree.merge", "iqtree.sampling", "iqtree.msub", "iqtree.merit", "iqtree.symtest_type"} {
		option, ok := IQTreeOptionByID(id)
		if !ok || len(option.Options) == 0 {
			t.Fatalf("finite-choice option %q is not a picklist: %#v", id, option)
		}
	}
}

func TestBuildIQTreeArgsUsesManagedInputAndAutoThreads(t *testing.T) {
	params := DefaultParams(IQTreeMethodDefinition(SequenceProtein))
	params["iqtree.ufboot"] = "1000"
	params["iqtree.extra_args"] = `--keep-ident --date-options "-u 0"`
	args, err := BuildIQTreeArgs(params, `C:\run\aligned.fasta`, `C:\run\iqtree-result`)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, expected := range []string{"-s C:\\run\\aligned.fasta", "--prefix C:\\run\\iqtree-result", "-m MFP", "--seed 1", "--ufboot 1000", "-T AUTO", "--threads-max " + strconv.Itoa(runtime.NumCPU()), "--redo", "--keep-ident", "--date-options -u 0"} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("args %q do not contain %q", joined, expected)
		}
	}
	for _, unrelatedDefault := range []string{"--dating", "--cptime", "--ninit", "--runs"} {
		if strings.Contains(joined, unrelatedDefault) {
			t.Fatalf("default args %q unexpectedly activate %q", joined, unrelatedDefault)
		}
	}
}

func TestBuildIQTreeArgsOmitsAutoThreadLimitForFixedThreads(t *testing.T) {
	params := DefaultParams(IQTreeMethodDefinition(SequenceProtein))
	params["iqtree.threads"] = "4"
	args, err := BuildIQTreeArgs(params, "aligned.fasta", "tree")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-T 4") || strings.Contains(joined, "--threads-max") {
		t.Fatalf("fixed-thread args = %q", joined)
	}
}

func TestBuildIQTreeArgsUsesCustomModelExpression(t *testing.T) {
	params := DefaultParams(IQTreeMethodDefinition(SequenceProtein))
	params["iqtree.model"] = "CUSTOM"
	params["iqtree.model_custom"] = "JTT+F+G4"
	args, err := BuildIQTreeArgs(params, "aligned.fasta", "tree")
	if err != nil {
		t.Fatal(err)
	}
	if joined := strings.Join(args, " "); !strings.Contains(joined, "-m JTT+F+G4") || strings.Contains(joined, "CUSTOM") {
		t.Fatalf("custom model args = %q", joined)
	}
}

func TestBuildIQTreeArgsRejectsInvalidStartingTreeBeforeIQTreeCrash(t *testing.T) {
	params := DefaultParams(IQTreeMethodDefinition(SequenceProtein))
	params["iqtree.starting_tree"] = "d"
	_, err := BuildIQTreeArgs(params, "aligned.fasta", "tree")
	if err == nil || !strings.Contains(err.Error(), "PARS, RAND") {
		t.Fatalf("invalid starting-tree error = %v", err)
	}
}

func TestBuildIQTreeArgsRejectsPHgoManagedOverrides(t *testing.T) {
	_, err := BuildIQTreeArgs(map[string]string{"iqtree.extra_args": "-s other.fasta"}, "aligned.fasta", "tree")
	if err == nil || !strings.Contains(err.Error(), "managed option -s") {
		t.Fatalf("managed override error = %v", err)
	}
	_, err = BuildIQTreeArgs(map[string]string{"iqtree.no_outfiles": "On"}, "aligned.fasta", "tree")
	if err == nil || !strings.Contains(err.Error(), "--no-outfiles") {
		t.Fatalf("no-outfiles error = %v", err)
	}
	_, err = BuildIQTreeArgs(map[string]string{"iqtree.extra_args": "--no-treefile"}, "aligned.fasta", "tree")
	if err == nil || !strings.Contains(err.Error(), "managed option --no-treefile") {
		t.Fatalf("no-treefile override error = %v", err)
	}
	_, err = BuildIQTreeArgs(map[string]string{"iqtree.extra_args": "--alisim simulated"}, "aligned.fasta", "tree")
	if err == nil || !strings.Contains(err.Error(), "separate non-inference workflow") {
		t.Fatalf("AliSim mode error = %v", err)
	}
}

func TestSplitIQTreeExtraArgsPreservesWindowsPaths(t *testing.T) {
	args, err := splitCommandLine(`--mdef "C:\Program Files\IQ-TREE\models.nex" --date-options "-u 0"`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--mdef", `C:\Program Files\IQ-TREE\models.nex`, "--date-options", "-u 0"}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("split args = %#v, want %#v", args, want)
	}
}

func TestParseIQTreeSelectedModel(t *testing.T) {
	report := "Best-fit model: TIM2+F+I+G4 chosen according to BIC"
	got := parseIQTreeSelectedModel(report)
	if got != "TIM2+F+I+G4" {
		t.Fatalf("selected model = %q", got)
	}
	if criterion := parseIQTreeSelectionCriterion(report); criterion != "BIC" {
		t.Fatalf("selection criterion = %q", criterion)
	}
}

func TestBuildIQTreeDecisionSummaryExplainsAutomaticChoices(t *testing.T) {
	plan := RunPlan{Kind: SequenceProtein, Settings: DefaultTreeSettings()}
	plan.Settings.InferenceProgram = InferenceProgramIQTree3
	plan.Settings.TreeMethod = TreeIQTree3
	plan.Settings.TreeParams = DefaultParams(IQTreeMethodDefinition(SequenceProtein))
	summary := buildIQTreeDecisionSummary(plan, "TIM2+F+I+G4", "Best-fit model: TIM2+F+I+G4 chosen according to BIC")
	if summary.Title != "Inference decision summary" || len(summary.Entries) < 6 {
		t.Fatalf("decision summary = %#v", summary)
	}
	joined := AnalysisDetailsPlainText([]AnalysisDetailGroup{summary})
	for _, expected := range []string{"TIM2+F+I+G4", "ModelFinder", "BIC", "Maximum likelihood", "AUTO", "protein", "→"} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("decision summary %q does not contain %q", joined, expected)
		}
	}
}
