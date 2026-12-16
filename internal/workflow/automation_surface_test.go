package workflow

import (
	"testing"

	"github.com/KiriKirby/phytozome-go/internal/model"
)

func TestAutomationSurfaceDescribesSupportedAndExcludedFeatures(t *testing.T) {
	surface := AutomationSurfaceDescription()
	if len(surface.Sources) != 5 {
		t.Fatalf("sources = %d, want 5", len(surface.Sources))
	}
	if got := surface.ExcludedSurfaces; len(got) != 3 || got[0] != "canvas" {
		t.Fatalf("excluded surfaces = %v", got)
	}
	if len(surface.FASTAHeaderModes) != 5 || surface.FASTAHeaderModes[4] != model.FastaHeaderModeDisplayName {
		t.Fatalf("FASTA modes = %v", surface.FASTAHeaderModes)
	}
	if len(surface.BLASTProgramSettings) != 4 || surface.BLASTProgramSettings[3].ID != "blastp" {
		t.Fatalf("BLAST program settings = %v", surface.BLASTProgramSettings)
	}
}

func TestSelectAutomationKeywordRows(t *testing.T) {
	rows := []model.KeywordResultRow{{GeneIdentifier: "a"}, {GeneIdentifier: "b"}, {GeneIdentifier: "c"}}
	selected, mask, err := selectAutomationKeywordRows(rows, []int{2, 0, 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(selected) != 2 || selected[0].GeneIdentifier != "c" || selected[1].GeneIdentifier != "a" {
		t.Fatalf("selected = %#v", selected)
	}
	if len(mask) != 3 || !mask[0] || mask[1] || !mask[2] {
		t.Fatalf("mask = %v", mask)
	}
	if _, _, err := selectAutomationKeywordRows(rows, []int{3}); err == nil {
		t.Fatal("expected out-of-range error")
	}
}

func TestUniqueAutomationQueryTermsUsesGeneLocusAndAliases(t *testing.T) {
	got := uniqueAutomationQueryTerms(AutomationQuery{Term: "AT1", GeneLocus: "LOC1", Aliases: []string{"at1", "ALT"}})
	if len(got) != 3 || got[0] != "AT1" || got[1] != "LOC1" || got[2] != "ALT" {
		t.Fatalf("terms = %v", got)
	}
}
