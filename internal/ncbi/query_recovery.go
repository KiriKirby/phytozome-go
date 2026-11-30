package ncbi

import (
	"context"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/KiriKirby/phytozome-go/internal/model"
)

const minNCBIRecoveryRunes = 5

type ncbiRecoveryCandidate struct {
	Term   string
	Method string
}

var (
	ncbiPipeNamespacePattern = regexp.MustCompile(`(?i)^(?:gi|gb|emb|dbj|ref|sp|tr|pir|prf|pdb|lcl)$`)
	ncbiLeadingDigitsPattern = regexp.MustCompile(`^\d+`)
	ncbiVersionSuffixPattern = regexp.MustCompile(`\.\d+$`)
)

// ncbiEmptyResultRecoveryCandidates creates source-agnostic identifier
// candidates.  It never decides whether recovery is allowed; callers may use
// it only after the complete original NCBI search returned zero rows.
func ncbiEmptyResultRecoveryCandidates(original string) []ncbiRecoveryCandidate {
	original = normalizeNCBIRecoveryInput(original)
	if utf8.RuneCountInString(original) < minNCBIRecoveryRunes {
		return nil
	}

	out := make([]ncbiRecoveryCandidate, 0, utf8.RuneCountInString(original))
	seen := map[string]struct{}{strings.ToLower(original): {}}
	add := func(term, method string) {
		term = strings.TrimSpace(term)
		if utf8.RuneCountInString(term) < minNCBIRecoveryRunes {
			return
		}
		key := strings.ToLower(term)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		out = append(out, ncbiRecoveryCandidate{Term: term, Method: method})
	}

	structured := make([]string, 0, 4)
	if token := firstNCBIHeaderToken(original); token != original {
		add(token, "FASTA/header token")
		structured = append(structured, token)
	}
	if token := ncbiPipeIdentifier(original); token != "" {
		add(token, "namespace/pipe identifier")
		structured = append(structured, token)
	}
	if token := stripNCBITrailingLabel(original); token != "" {
		add(token, "trailing label")
		structured = append(structured, token)
	}

	for _, base := range append(append([]string(nil), structured...), original) {
		if versionless := ncbiVersionSuffixPattern.ReplaceAllString(base, ""); versionless != base {
			add(versionless, "accession version")
		}
	}

	// Prefer truncating meaningful structured roots.  The unmodified input is
	// still included last so arbitrary identifier styles retain CYP-like
	// character-by-character recovery down to five Unicode characters.
	bases := append(append([]string(nil), structured...), original)
	for _, base := range bases {
		runes := []rune(strings.TrimSpace(base))
		for keep := len(runes) - 1; keep >= minNCBIRecoveryRunes; keep-- {
			add(string(runes[:keep]), "right truncation")
		}
	}
	return out
}

func normalizeNCBIRecoveryInput(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, `\|`, "|")
	value = strings.ReplaceAll(value, "｜", "|")
	value = strings.TrimSpace(strings.TrimPrefix(value, ">"))
	return strings.Trim(value, "\"'` ")
}

func firstNCBIHeaderToken(value string) string {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func ncbiPipeIdentifier(value string) string {
	parts := strings.Split(value, "|")
	for i := 0; i+1 < len(parts); i++ {
		if !ncbiPipeNamespacePattern.MatchString(strings.TrimSpace(parts[i])) {
			continue
		}
		next := strings.TrimSpace(parts[i+1])
		if strings.EqualFold(strings.TrimSpace(parts[i]), "gi") {
			return ncbiLeadingDigitsPattern.FindString(next)
		}
		if next != "" && !ncbiPipeNamespacePattern.MatchString(next) {
			return next
		}
	}
	return ""
}

func stripNCBITrailingLabel(value string) string {
	index := strings.LastIndex(value, "_")
	if index < minNCBIRecoveryRunes || index+1 >= len(value) {
		return ""
	}
	base, suffix := strings.TrimSpace(value[:index]), strings.TrimSpace(value[index+1:])
	if !ncbiVersionSuffixPattern.MatchString(base) || !containsLetter(suffix) {
		return ""
	}
	for _, ch := range suffix {
		if !unicode.IsLetter(ch) && !unicode.IsDigit(ch) && ch != '-' && ch != '.' {
			return ""
		}
	}
	return base
}

func containsLetter(value string) bool {
	for _, ch := range value {
		if unicode.IsLetter(ch) {
			return true
		}
	}
	return false
}

func (c *Client) RecoverEmptyProteinSearch(ctx context.Context, species model.SpeciesCandidate, originalTerm string, limit int) ([]model.KeywordResultRow, error) {
	for _, candidate := range ncbiEmptyResultRecoveryCandidates(originalTerm) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Each candidate retains the protein search type's documented
		// protein -> nuccore -> Gene/ELink behavior. This is slower than probing
		// protein alone, but avoids losing a recoverable sequence that exists
		// only through the normal linked fallback chain.
		rows, err := c.SearchProteinRows(ctx, species, candidate.Term, limit)
		if err != nil {
			return nil, err
		}
		rows = relevantNCBIRecoveryRows(rows, candidate.Term)
		if len(rows) > 0 {
			return annotateNCBIRecoveredRows(rows, originalTerm, candidate), nil
		}
	}
	return nil, nil
}

// RecoverEmptyKeywordRows is an explicit workflow step. Callers must first run
// the complete ordinary Search term, and, when the UI offers it, finish the
// user's strict Gene-locus fallback decision. Keeping recovery outside
// SearchKeywordRows makes that ordering enforceable and testable.
func (c *Client) RecoverEmptyKeywordRows(ctx context.Context, species model.SpeciesCandidate, originalTerm string) ([]model.KeywordResultRow, error) {
	if SearchTypeIDFromSpeciesCandidate(species) == "protein" {
		return c.RecoverEmptyProteinSearch(ctx, species, originalTerm, defaultRetMax)
	}
	return c.recoverEmptyGenericSearch(ctx, species, originalTerm)
}

// SearchKeywordRowsByGeneLocus keeps the priority path strict.  Gene-locus
// priority is a separate exact lookup and must not inherit empty-result query
// recovery from ordinary per-row Search term searches.
func (c *Client) SearchKeywordRowsByGeneLocus(ctx context.Context, species model.SpeciesCandidate, locus string) ([]model.KeywordResultRow, error) {
	locus = strings.TrimSpace(locus)
	if locus == "" {
		return nil, nil
	}
	var (
		rows []model.KeywordResultRow
		err  error
	)
	if SearchTypeIDFromSpeciesCandidate(species) == "protein" {
		rows, err = c.SearchProteinRows(ctx, species, locus, defaultRetMax)
	} else {
		rows, err = c.searchGenericKeywordRows(ctx, species, locus)
	}
	if err != nil {
		return nil, err
	}
	exact := rows[:0]
	for _, row := range rows {
		if equalNCBIIdentifier(row.GeneLocus, locus) || equalNCBIIdentifier(row.GeneIdentifier, locus) {
			exact = append(exact, row)
		}
	}
	return exact, nil
}

func equalNCBIIdentifier(left, right string) bool {
	return strings.EqualFold(strings.TrimSpace(left), strings.TrimSpace(right))
}

func (c *Client) recoverEmptyGenericSearch(ctx context.Context, species model.SpeciesCandidate, originalTerm string) ([]model.KeywordResultRow, error) {
	spec := SearchTypeFromSpeciesCandidate(species)
	for _, candidate := range ncbiEmptyResultRecoveryCandidates(originalTerm) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Keep the chosen search type's normal direct/ELink behavior for every
		// candidate; this function does not call recovery recursively.
		rows, err := c.searchGenericKeywordRows(ctx, SyntheticSpeciesCandidate(spec.ID), candidate.Term)
		if err != nil {
			return nil, err
		}
		rows = relevantNCBIRecoveryRows(rows, candidate.Term)
		if len(rows) > 0 {
			return annotateNCBIRecoveredRows(rows, originalTerm, candidate), nil
		}
	}
	return nil, nil
}

func verifiedNCBIOriginalRows(rows []model.KeywordResultRow, original string) []model.KeywordResultRow {
	needle, structured := ncbiStructuredIdentifierNeedle(original)
	if !structured {
		return rows
	}
	return relevantNCBIRecoveryRows(rows, needle)
}

func ncbiStructuredIdentifierNeedle(value string) (string, bool) {
	value = normalizeNCBIRecoveryInput(value)
	if token := ncbiPipeIdentifier(value); token != "" {
		return token, true
	}
	if strings.ContainsAny(value, "._|") && !strings.ContainsAny(value, " \t\r\n") {
		hasLetter, hasDigit := false, false
		for _, ch := range value {
			hasLetter = hasLetter || unicode.IsLetter(ch)
			hasDigit = hasDigit || unicode.IsDigit(ch)
		}
		if hasLetter && hasDigit {
			return value, true
		}
	}
	return "", false
}

func relevantNCBIRecoveryRows(rows []model.KeywordResultRow, candidate string) []model.KeywordResultRow {
	needle := normalizeNCBIRecoveryMatch(candidate)
	if utf8.RuneCountInString(needle) < minNCBIRecoveryRunes {
		return nil
	}
	out := make([]model.KeywordResultRow, 0, len(rows))
	for _, row := range rows {
		values := []string{
			row.ProteinID, row.TranscriptID, row.GeneLocus, row.GeneIdentifier,
			row.SequenceID, row.Aliases, row.Symbols, row.Synonyms,
			row.Description, row.AutoDefine,
		}
		for key, value := range row.ExtraColumns {
			if strings.Contains(strings.ToLower(key), "search_term") || strings.Contains(strings.ToLower(key), "keyword") {
				continue
			}
			values = append(values, value)
		}
		matched := false
		for _, value := range values {
			if strings.Contains(normalizeNCBIRecoveryMatch(value), needle) {
				matched = true
				break
			}
		}
		if matched {
			out = append(out, row)
		}
	}
	return out
}

func normalizeNCBIRecoveryMatch(value string) string {
	var b strings.Builder
	for _, ch := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsLetter(ch) || unicode.IsDigit(ch) {
			b.WriteRune(ch)
		}
	}
	return b.String()
}

func annotateNCBIRecoveredRows(rows []model.KeywordResultRow, original string, candidate ncbiRecoveryCandidate) []model.KeywordResultRow {
	out := append([]model.KeywordResultRow(nil), rows...)
	for i := range out {
		if out[i].ExtraColumns == nil {
			out[i].ExtraColumns = make(map[string]string)
		} else {
			extra := make(map[string]string, len(out[i].ExtraColumns)+4)
			for key, value := range out[i].ExtraColumns {
				extra[key] = value
			}
			out[i].ExtraColumns = extra
		}
		out[i].SearchTerm = strings.TrimSpace(original)
		out[i].SearchType = firstNonEmpty(out[i].SearchType, "NCBI search") + "; empty-result recovery"
		out[i].ExtraColumns["ncbi_query_recovery"] = "empty-result only"
		out[i].ExtraColumns["ncbi_original_search_term"] = strings.TrimSpace(original)
		out[i].ExtraColumns["ncbi_matched_search_term"] = candidate.Term
		out[i].ExtraColumns["ncbi_query_recovery_method"] = candidate.Method
	}
	return out
}
