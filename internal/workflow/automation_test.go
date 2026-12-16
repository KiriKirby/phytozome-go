package workflow

import (
	"context"
	"io"
	"testing"

	"github.com/KiriKirby/phytozome-go/internal/model"
)

func TestRunBatchContinueOnErrorReturnsPerJobErrorsWhenAllFail(t *testing.T) {
	engine := NewAutomationEngine(io.Discard, nil)
	result, err := engine.RunBatch(context.Background(), AutomationBatchRequest{
		ContinueOnError: true,
		Jobs:            []AutomationJobRequest{{Name: ""}},
	})
	if err != nil {
		t.Fatalf("RunBatch returned aggregate error: %v", err)
	}
	if result.Failed != 1 || result.Succeeded != 0 {
		t.Fatalf("counts = succeeded %d, failed %d", result.Succeeded, result.Failed)
	}
	if result.Jobs[0].Error == "" {
		t.Fatal("failed job did not retain its job-level error")
	}
}

func TestResolveAutomationSpeciesPrefersExactAlias(t *testing.T) {
	candidates := []model.SpeciesCandidate{
		{ProteomeID: 1, GenomeLabel: "Example plant v1", SearchAlias: "example"},
		{ProteomeID: 2, GenomeLabel: "Example plant v2", SearchAlias: "example-v2", IsOfficial: true},
	}
	got, err := resolveAutomationSpecies(candidates, AutomationSourceSelector{Species: "example-v2"})
	if err != nil {
		t.Fatal(err)
	}
	if got.ProteomeID != 2 {
		t.Fatalf("proteome id = %d, want 2", got.ProteomeID)
	}
}

func TestApplyAutomationBlastOptionsUsesLocalForPhytozome(t *testing.T) {
	request := model.DefaultBlastRequest(model.SpeciesCandidate{})
	applyAutomationBlastOptions(&request, AutomationBlastOptions{}, "phytozome")
	if request.Program != "local:BLASTP" {
		t.Fatalf("program = %q", request.Program)
	}
	if request.SequenceKind != model.SequenceProtein || request.TargetType != "proteome" {
		t.Fatalf("request is not a protein/proteome request: %#v", request)
	}
}

func TestAutomationFamilyDefaultsMatchInteractiveFamilyMerge(t *testing.T) {
	settings := automationFamilySettings(AutomationFamilyOptions{})
	if !settings.Enabled || !settings.MergeAllQueries || !settings.MergeRowsByTarget || !settings.KeepBestHitPerTarget {
		t.Fatalf("unexpected family defaults: %#v", settings)
	}
	if settings.RankingTieBreakerOrder != model.DefaultFamilyRankingOrder {
		t.Fatalf("ranking = %q", settings.RankingTieBreakerOrder)
	}
}
