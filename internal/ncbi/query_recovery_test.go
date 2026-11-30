package ncbi

import (
	"reflect"
	"testing"

	"github.com/KiriKirby/phytozome-go/internal/model"
)

func TestNCBIEmptyResultRecoveryCandidatesAreGenericAndOrdered(t *testing.T) {
	tests := []struct {
		name string
		term string
		want []ncbiRecoveryCandidate
	}{
		{
			name: "trailing display label",
			term: "MODEL123.4_Display7",
			want: []ncbiRecoveryCandidate{
				{Term: "MODEL123.4", Method: "trailing label"},
				{Term: "MODEL123", Method: "accession version"},
			},
		},
		{
			name: "escaped GI wrapper",
			term: `gi\|12345678_Label`,
			want: []ncbiRecoveryCandidate{
				{Term: "12345678", Method: "namespace/pipe identifier"},
			},
		},
		{
			name: "standard pipe wrapper",
			term: "ref|XP_012345.6|description",
			want: []ncbiRecoveryCandidate{
				{Term: "XP_012345.6", Method: "namespace/pipe identifier"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ncbiEmptyResultRecoveryCandidates(tt.term)
			if len(got) < len(tt.want) || !reflect.DeepEqual(got[:len(tt.want)], tt.want) {
				t.Fatalf("candidates for %q = %#v, want prefix %#v", tt.term, got, tt.want)
			}
			for _, candidate := range got {
				if len([]rune(candidate.Term)) < minNCBIRecoveryRunes {
					t.Fatalf("candidate %q is shorter than %d runes", candidate.Term, minNCBIRecoveryRunes)
				}
			}
		})
	}
}

func TestNCBIEmptyResultRecoveryDoesNotSpecialCaseExamples(t *testing.T) {
	got := ncbiEmptyResultRecoveryCandidates("ABCD.1_Label")
	if len(got) == 0 || got[0].Term != "ABCD.1" {
		t.Fatalf("generic identifier was not parsed: %#v", got)
	}
}

func TestRelevantNCBIRecoveryRowsRejectsUnrelatedBroadHits(t *testing.T) {
	rows := []model.KeywordResultRow{
		{ProteinID: "XP_ABC123.1", Description: "matching protein"},
		{ProteinID: "XP_OTHER.1", Description: "unrelated protein"},
	}
	got := relevantNCBIRecoveryRows(rows, "ABC123")
	if len(got) != 1 || got[0].ProteinID != "XP_ABC123.1" {
		t.Fatalf("verified rows = %#v", got)
	}
}

func TestVerifiedNCBIOriginalRowsRejectsPipeAndIdentifierParserNoise(t *testing.T) {
	rows := []model.KeywordResultRow{{ProteinID: "XP_OTHER.1", Description: "unrelated reductase"}}
	for _, term := range []string{"gi|12345678|Label", "Model_1234.1"} {
		if got := verifiedNCBIOriginalRows(rows, term); len(got) != 0 {
			t.Fatalf("verified rows for %q = %#v, want no unrelated parser noise", term, got)
		}
	}
	if got := verifiedNCBIOriginalRows(rows, "reductase"); len(got) != 1 {
		t.Fatalf("ordinary keyword rows were filtered: %#v", got)
	}
}

func TestVerifiedNCBIOriginalRowsKeepsStructuredExactMatch(t *testing.T) {
	rows := []model.KeywordResultRow{{ProteinID: "XP_012345.6", Description: "sample protein"}}
	if got := verifiedNCBIOriginalRows(rows, "XP_012345.6"); len(got) != 1 {
		t.Fatalf("exact structured identifier row was filtered: %#v", got)
	}
}

func TestAnnotateNCBIRecoveredRowsPreservesOriginalTerm(t *testing.T) {
	rows := annotateNCBIRecoveredRows([]model.KeywordResultRow{{
		SearchTerm:   "ABC123.4",
		SearchType:   "NCBI protein accession",
		ExtraColumns: map[string]string{"existing": "value"},
	}}, "ABC123.4_Display", ncbiRecoveryCandidate{Term: "ABC123.4", Method: "trailing label"})
	if rows[0].SearchTerm != "ABC123.4_Display" {
		t.Fatalf("SearchTerm = %q", rows[0].SearchTerm)
	}
	if rows[0].ExtraColumns["ncbi_matched_search_term"] != "ABC123.4" || rows[0].ExtraColumns["ncbi_query_recovery_method"] != "trailing label" {
		t.Fatalf("missing recovery provenance: %#v", rows[0].ExtraColumns)
	}
	if rows[0].ExtraColumns["existing"] != "value" {
		t.Fatalf("existing metadata was lost: %#v", rows[0].ExtraColumns)
	}
}
