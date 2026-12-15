package model

import (
	"fmt"
	"strconv"
	"strings"
)

const DefaultFamilyRankingOrder = "39>,35>,36>,38>"

type FamilyRankingRule struct {
	Code        string
	Direction   byte
	StatusOrder string
	column      FamilyRankingColumn
}

type FamilyRankingColumn struct {
	Code        string
	LegacyCode  string
	Name        string
	Kind        string
	StatusCodes string
	StatusHelp  string
	number      func(BlastResultRow) (float64, bool)
	status      func(BlastResultRow) string
}

func FamilyRankingColumns() []FamilyRankingColumn {
	return append([]FamilyRankingColumn(nil), familyRankingColumns...)
}

func ParseFamilyBlastRanking(value string) ([]FamilyRankingRule, error) {
	value = strings.ReplaceAll(value, "，", ",")
	parts := strings.Split(value, ",")
	rules := make([]FamilyRankingRule, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for index, raw := range parts {
		token := strings.TrimSpace(raw)
		if token == "" {
			return nil, fmt.Errorf("ranking item %d is empty", index+1)
		}
		column, suffix, ok := familyRankingColumnForToken(token)
		if !ok {
			return nil, fmt.Errorf("ranking item %q uses an unknown column number", token)
		}
		if seen[column.Code] {
			return nil, fmt.Errorf("ranking column %q is listed more than once", column.Code)
		}
		seen[column.Code] = true
		rule := FamilyRankingRule{Code: column.Code, column: column}
		if column.Kind == "number" || column.Kind == "motif" {
			if suffix != ">" && suffix != "<" {
				return nil, fmt.Errorf("numeric column number %q must end in > (larger is better) or < (smaller is better)", column.Code)
			}
			rule.Direction = suffix[0]
		} else {
			order := strings.ToUpper(suffix)
			if len(order) != len(column.StatusCodes) {
				return nil, fmt.Errorf("status column number %q must rank every state exactly once using %s", column.Code, column.StatusCodes)
			}
			for _, code := range column.StatusCodes {
				if strings.Count(order, string(code)) != 1 {
					return nil, fmt.Errorf("status column number %q must rank every state exactly once using %s", column.Code, column.StatusCodes)
				}
			}
			rule.StatusOrder = order
		}
		rules = append(rules, rule)
	}
	if len(rules) == 0 {
		return nil, fmt.Errorf("ranking order is empty")
	}
	return rules, nil
}

// CompareFamilyBlastRows returns -1 when left is preferred, +1 when right is
// preferred, and 0 when every usable fallback rule ties. A rule is skipped if
// either row has no usable value for that column.
func CompareFamilyBlastRows(left, right BlastResultRow, rules []FamilyRankingRule) int {
	for _, rule := range rules {
		if rule.column.Kind == "status" {
			leftState := rule.column.status(left)
			rightState := rule.column.status(right)
			leftRank := strings.IndexByte(rule.StatusOrder, leftState[0])
			rightRank := strings.IndexByte(rule.StatusOrder, rightState[0])
			if leftRank < 0 || rightRank < 0 || leftRank == rightRank {
				continue
			}
			if leftRank < rightRank {
				return -1
			}
			return 1
		}
		leftValue, leftOK := rule.column.number(left)
		rightValue, rightOK := rule.column.number(right)
		if !leftOK || !rightOK || leftValue == rightValue {
			continue
		}
		leftBetter := leftValue > rightValue
		if rule.Direction == '<' {
			leftBetter = leftValue < rightValue
		}
		if leftBetter {
			return -1
		}
		return 1
	}
	return 0
}

func familyRankingColumnForToken(token string) (FamilyRankingColumn, string, bool) {
	lower := strings.ToLower(strings.TrimSpace(token))
	digits := 0
	for digits < len(lower) && lower[digits] >= '0' && lower[digits] <= '9' {
		digits++
	}
	if digits > 0 {
		code := strings.TrimLeft(lower[:digits], "0")
		if code == "" {
			code = "0"
		}
		for _, column := range familyRankingColumns {
			if column.Code == code {
				return column, strings.TrimSpace(lower[digits:]), true
			}
		}
		return FamilyRankingColumn{}, "", false
	}
	// Accept the short codes written by the immediately preceding release so
	// saved settings remain readable. New UI defaults and documentation expose
	// only the stable numeric column numbers.
	for _, column := range familyRankingColumns {
		if strings.HasPrefix(lower, column.LegacyCode) {
			return column, strings.TrimSpace(lower[len(column.LegacyCode):]), true
		}
	}
	return FamilyRankingColumn{}, "", false
}

func rankingFloat(value string) (float64, bool) {
	value = strings.TrimSpace(strings.TrimSuffix(value, "%"))
	if value == "" {
		return 0, false
	}
	parsed, err := strconv.ParseFloat(value, 64)
	return parsed, err == nil
}

func rankingMotifCount(row BlastResultRow) (float64, bool) {
	value := strings.TrimSpace(row.PhgoMotifMatches)
	if value == "" {
		return 0, row.MotifCheckerEnabled
	}
	count := 0
	for _, item := range strings.Split(value, ",") {
		if strings.TrimSpace(item) != "" {
			count++
		}
	}
	return float64(count), true
}

func rankingStatus(value string, mapping map[string]byte, blank byte) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return string(blank)
	}
	if code, ok := mapping[value]; ok {
		return string(code)
	}
	return "?"
}

func rankingBooleanStatus(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return "N"
	}
	switch value {
	case "false", "no", "0", "none":
		return "A"
	default:
		return "B"
	}
}

func numericColumn(code, name string, getter func(BlastResultRow) (float64, bool)) FamilyRankingColumn {
	return FamilyRankingColumn{Code: code, Name: name, Kind: "number", number: getter}
}

func stringNumericColumn(code, name string, getter func(BlastResultRow) string) FamilyRankingColumn {
	return numericColumn(code, name, func(row BlastResultRow) (float64, bool) { return rankingFloat(getter(row)) })
}

func intColumn(code, name string, getter func(BlastResultRow) int) FamilyRankingColumn {
	return numericColumn(code, name, func(row BlastResultRow) (float64, bool) { return float64(getter(row)), true })
}

func floatColumn(code, name string, getter func(BlastResultRow) float64) FamilyRankingColumn {
	return numericColumn(code, name, func(row BlastResultRow) (float64, bool) { return getter(row), true })
}

func statusColumn(code, name, codes, help string, getter func(BlastResultRow) string) FamilyRankingColumn {
	return FamilyRankingColumn{Code: code, Name: name, Kind: "status", StatusCodes: codes, StatusHelp: help, status: getter}
}

// Keep longer codes before their prefixes so token parsing is unambiguous.
var familyRankingColumns = numberFamilyRankingColumns([]FamilyRankingColumn{
	stringNumericColumn("fsa", "family semantic agreement percent", func(r BlastResultRow) string { return r.FamilySemanticAgreementPercent }),
	intColumn("fsm", "family semantic annotation match count", func(r BlastResultRow) int { return r.FamilySemanticAnnotationMatchCount }),
	stringNumericColumn("fcc", "family consensus coverage percent", func(r BlastResultRow) string { return r.FamilyConsensusCoveragePercent }),
	intColumn("fcs", "family consensus support", func(r BlastResultRow) int { return r.FamilyConsensusSupport }),
	intColumn("fcz", "family consensus size", func(r BlastResultRow) int { return r.FamilyConsensusSize }),
	stringNumericColumn("tuc", "target / UniProt canonical length percent", func(r BlastResultRow) string { return r.TargetUniProtCanonicalLengthPercent }),
	stringNumericColumn("uac", "UniProt annotation score", func(r BlastResultRow) string { return r.UniProtAnnotationScore }),
	stringNumericColumn("ucl", "UniProt canonical length", func(r BlastResultRow) string { return r.UniProtCanonicalLength }),
	stringNumericColumn("ipc", "InterPro coverage percent", func(r BlastResultRow) string { return r.InterProCoveragePercent }),
	statusColumn("irc", "InterPro conserved-region status", "ABCDN", "A=present, B=partial, C=uncertain, D=missing, N=blank", func(r BlastResultRow) string {
		return rankingStatus(r.InterProConservedRegionStatus, map[string]byte{"present": 'A', "partial": 'B', "uncertain": 'C', "missing": 'D'}, 'N')
	}),
	statusColumn("uen", "UniProt reviewed status", "ABN", "A=reviewed, B=unreviewed, N=blank", func(r BlastResultRow) string {
		return rankingStatus(r.UniProtReviewed, map[string]byte{"reviewed": 'A', "unreviewed": 'B'}, 'N')
	}),
	statusColumn("ufr", "UniProt fragment status", "ABN", "A=not fragment, B=fragment, N=blank", func(r BlastResultRow) string { return rankingBooleanStatus(r.UniProtFragment) }),
	statusColumn("usc", "UniProt sequence caution", "ABN", "A=no caution, B=caution, N=blank", func(r BlastResultRow) string { return rankingBooleanStatus(r.UniProtSequenceCaution) }),
	statusColumn("ien", "InterPro entry-name comparison", "ABCN", "A=green, B=yellow, C=other, N=blank", func(r BlastResultRow) string {
		return rankingStatus(r.InterProEntryNameComparison, map[string]byte{"green": 'A', "yellow": 'B', "red": 'C'}, 'N')
	}),
	statusColumn("iet", "InterPro entry-type comparison", "ABCN", "A=green, B=yellow, C=other, N=blank", func(r BlastResultRow) string {
		return rankingStatus(r.InterProEntryTypeComparison, map[string]byte{"green": 'A', "yellow": 'B', "red": 'C'}, 'N')
	}),
	statusColumn("icp", "InterPro coverage comparison", "ABCN", "A=green, B=yellow, C=other, N=blank", func(r BlastResultRow) string {
		return rankingStatus(r.InterProCoverageComparison, map[string]byte{"green": 'A', "yellow": 'B', "red": 'C'}, 'N')
	}),
	statusColumn("imr", "InterPro match-regions comparison", "ABCN", "A=green, B=yellow, C=other, N=blank", func(r BlastResultRow) string {
		return rankingStatus(r.InterProMatchRegionsComparison, map[string]byte{"green": 'A', "yellow": 'B', "red": 'C'}, 'N')
	}),
	statusColumn("iac", "InterPro accessions comparison", "ABCN", "A=green, B=yellow, C=other, N=blank", func(r BlastResultRow) string {
		return rankingStatus(r.InterProAccessionsComparison, map[string]byte{"green": 'A', "yellow": 'B', "red": 'C'}, 'N')
	}),
	statusColumn("isa", "InterPro signature-accessions comparison", "ABCN", "A=green, B=yellow, C=other, N=blank", func(r BlastResultRow) string {
		return rankingStatus(r.InterProSignatureAccessionsComparison, map[string]byte{"green": 'A', "yellow": 'B', "red": 'C'}, 'N')
	}),
	statusColumn("ipa", "InterPro Pfam-accessions comparison", "ABCN", "A=green, B=yellow, C=other, N=blank", func(r BlastResultRow) string {
		return rankingStatus(r.InterProPfamAccessionsComparison, map[string]byte{"green": 'A', "yellow": 'B', "red": 'C'}, 'N')
	}),
	intColumn("hn", "hit number", func(r BlastResultRow) int { return r.HitNumber }),
	intColumn("hs", "HSP number", func(r BlastResultRow) int { return r.HSPNumber }),
	intColumn("al", "alignment length", func(r BlastResultRow) int { return r.AlignLength }),
	intColumn("qf", "query from", func(r BlastResultRow) int { return r.QueryFrom }),
	intColumn("qt", "query to", func(r BlastResultRow) int { return r.QueryTo }),
	intColumn("tf", "target from", func(r BlastResultRow) int { return r.TargetFrom }),
	intColumn("tt", "target to", func(r BlastResultRow) int { return r.TargetTo }),
	intColumn("mm", "mismatches", func(r BlastResultRow) int { return r.Mismatches }),
	intColumn("go", "gap openings", func(r BlastResultRow) int { return r.GapOpenings }),
	intColumn("id", "identical residues", func(r BlastResultRow) int { return r.Identical }),
	intColumn("po", "positive residues", func(r BlastResultRow) int { return r.Positives }),
	intColumn("gp", "gaps", func(r BlastResultRow) int { return r.Gaps }),
	intColumn("ql", "query length", func(r BlastResultRow) int { return r.QueryLength }),
	intColumn("tl", "target length", func(r BlastResultRow) int { return r.TargetLength }),
	floatColumn("i", "percent identity", func(r BlastResultRow) float64 { return r.PercentIdentity }),
	floatColumn("c", "query coverage percent", func(r BlastResultRow) float64 { return r.AlignQueryLengthPercent }),
	floatColumn("b", "bit score", func(r BlastResultRow) float64 { return r.Bitscore }),
	stringNumericColumn("e", "E-value", func(r BlastResultRow) string { return r.EValue }),
	{Code: "m", Name: "motif match count", Kind: "motif", number: rankingMotifCount},
})

func numberFamilyRankingColumns(columns []FamilyRankingColumn) []FamilyRankingColumn {
	for index := range columns {
		columns[index].LegacyCode = columns[index].Code
		columns[index].Code = strconv.Itoa(index + 1)
	}
	return columns
}
