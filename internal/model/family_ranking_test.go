package model

import "testing"

func TestParseFamilyBlastRankingAcceptsChineseCommaAndDefaultDirections(t *testing.T) {
	rules, err := ParseFamilyBlastRanking("m>，i>, c>, e>")
	if err != nil {
		t.Fatalf("ParseFamilyBlastRanking: %v", err)
	}
	if len(rules) != 4 || rules[0].Code != "m" || rules[3].Direction != '>' {
		t.Fatalf("rules = %#v", rules)
	}
}

func TestParseFamilyBlastRankingRejectsUnknownDuplicateAndIncompleteStatus(t *testing.T) {
	for _, value := range []string{"unknown>", "i>,i<", "ircABC"} {
		if _, err := ParseFamilyBlastRanking(value); err == nil {
			t.Fatalf("ParseFamilyBlastRanking(%q) unexpectedly succeeded", value)
		}
	}
}

func TestCompareFamilyBlastRowsUsesFallbackAndSkipsMissingNumericValues(t *testing.T) {
	rules, err := ParseFamilyBlastRanking("ipc>,i>")
	if err != nil {
		t.Fatal(err)
	}
	left := BlastResultRow{InterProCoveragePercent: "", PercentIdentity: 80}
	right := BlastResultRow{InterProCoveragePercent: "75", PercentIdentity: 70}
	if got := CompareFamilyBlastRows(left, right, rules); got >= 0 {
		t.Fatalf("fallback comparison = %d, want left preferred", got)
	}
}

func TestCompareFamilyBlastRowsKeepsExactTies(t *testing.T) {
	rules, _ := ParseFamilyBlastRanking(DefaultFamilyRankingOrder)
	left := BlastResultRow{PercentIdentity: 80, AlignQueryLengthPercent: 90, EValue: "1e-20"}
	if got := CompareFamilyBlastRows(left, left, rules); got != 0 {
		t.Fatalf("exact tie comparison = %d, want 0", got)
	}
}
