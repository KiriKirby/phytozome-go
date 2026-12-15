package model

import "testing"

func TestDefaultBlastRequestMatchesPhytozomeDefaults(t *testing.T) {
	request := DefaultBlastRequest(SpeciesCandidate{ProteomeID: 167})
	if request.Program != "BLASTN" || request.EValue != "0.1" || request.ComparisonMatrix != "BLOSUM62" || request.WordLength != "default" || request.AlignmentsToShow != 100 || !request.AllowGaps || !request.FilterQuery {
		t.Fatalf("unexpected shared BLAST defaults: %#v", request)
	}
}

func TestLocalBlastParameterNormalizationIsProviderNeutral(t *testing.T) {
	if got := LocalBlastEValue("-1"); got != "0.1" {
		t.Fatalf("legacy E-value normalized to %q, want 0.1", got)
	}
	for _, test := range []struct {
		program string
		value   string
		want    string
	}{
		{"blastn", "default", "7"},
		{"local:BLASTN", "0", "7"},
		{"blastp", "default", ""},
		{"blastx", "5", "5"},
	} {
		if got := LocalBlastWordLength(test.value, test.program); got != test.want {
			t.Errorf("LocalBlastWordLength(%q, %q) = %q, want %q", test.value, test.program, got, test.want)
		}
	}
	if got := LocalBlastMaxTargets(0); got != 100 {
		t.Fatalf("zero maximum targets normalized to %d, want 100", got)
	}
}
