package model

import (
	"reflect"
	"strconv"
	"testing"
)

func TestParseFamilyBlastRankingAcceptsChineseCommaAndDefaultDirections(t *testing.T) {
	rules, err := ParseFamilyBlastRanking("39>，35>, 36>, 38>")
	if err != nil {
		t.Fatalf("ParseFamilyBlastRanking: %v", err)
	}
	if len(rules) != 4 || rules[0].Code != "39" || rules[3].Code != "38" || rules[3].Direction != '>' {
		t.Fatalf("rules = %#v", rules)
	}
}

func TestParseFamilyBlastRankingRejectsUnknownDuplicateAndIncompleteStatus(t *testing.T) {
	for _, value := range []string{"unknown>", "35>,35<", "10ABC"} {
		if _, err := ParseFamilyBlastRanking(value); err == nil {
			t.Fatalf("ParseFamilyBlastRanking(%q) unexpectedly succeeded", value)
		}
	}
}

func TestCompareFamilyBlastRowsUsesFallbackAndSkipsMissingNumericValues(t *testing.T) {
	rules, err := ParseFamilyBlastRanking("9>,35>")
	if err != nil {
		t.Fatal(err)
	}
	left := BlastResultRow{InterProCoveragePercent: "", PercentIdentity: 80}
	right := BlastResultRow{InterProCoveragePercent: "75", PercentIdentity: 70}
	if got := CompareFamilyBlastRows(left, right, rules); got >= 0 {
		t.Fatalf("fallback comparison = %d, want left preferred", got)
	}
}

func TestFamilyBlastRankingUsesStableNumericColumnNumbers(t *testing.T) {
	columns := FamilyRankingColumns()
	if len(columns) != 39 {
		t.Fatalf("column count = %d, want 39", len(columns))
	}
	for index, column := range columns {
		want := strconv.Itoa(index + 1)
		if column.Code != want {
			t.Fatalf("column %d number = %q, want %q", index, column.Code, want)
		}
	}
	if DefaultFamilyRankingOrder != "39>,35>,36>,38>" {
		t.Fatalf("default order = %q", DefaultFamilyRankingOrder)
	}
}

func TestParseFamilyBlastRankingReadsPreviousShortCodesForSnapshotCompatibility(t *testing.T) {
	rules, err := ParseFamilyBlastRanking("m>,i>,c>,e>")
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{rules[0].Code, rules[1].Code, rules[2].Code, rules[3].Code}; !reflect.DeepEqual(got, []string{"39", "35", "36", "38"}) {
		t.Fatalf("legacy codes resolved to %#v", got)
	}
}

func TestCompareFamilyBlastRowsKeepsExactTies(t *testing.T) {
	rules, _ := ParseFamilyBlastRanking(DefaultFamilyRankingOrder)
	left := BlastResultRow{PercentIdentity: 80, AlignQueryLengthPercent: 90, EValue: "1e-20"}
	if got := CompareFamilyBlastRows(left, left, rules); got != 0 {
		t.Fatalf("exact tie comparison = %d, want 0", got)
	}
}
