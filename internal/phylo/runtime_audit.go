package phylo

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
)

func BuildAnalysisDetails(plan RunPlan, engineName string, engineVersion string, command []string, extra []AnalysisDetailGroup) []AnalysisDetailGroup {
	settingsJSON, _ := json.MarshalIndent(plan.Settings, "", "  ")
	commandJSON, _ := json.MarshalIndent(command, "", "  ")
	recordSummary := map[string]any{
		"sequence_kind":         plan.Kind,
		"taxa":                  len(plan.Records),
		"input_fingerprint":     plan.Fingerprints.Input,
		"alignment_fingerprint": plan.Fingerprints.Alignment,
		"tree_fingerprint":      plan.Fingerprints.Tree,
		"preview_fingerprint":   plan.Fingerprints.Preview,
	}
	recordJSON, _ := json.MarshalIndent(recordSummary, "", "  ")
	groups := []AnalysisDetailGroup{
		{Title: "Program", Entries: []AnalysisDetailEntry{
			{Name: "Tree inference program", Value: strings.TrimSpace(engineName)},
			{Name: "Version", Value: strings.TrimSpace(engineVersion)},
			{Name: "Exact command argv", Value: string(commandJSON)},
		}},
		{Title: "PHgo settings", Entries: []AnalysisDetailEntry{
			{Name: "Complete normalized settings", Value: string(settingsJSON)},
		}},
		{Title: "Input and cache", Entries: []AnalysisDetailEntry{
			{Name: "Run identity", Value: strings.TrimSpace(plan.SessionID) + "/" + strings.TrimSpace(plan.RunID)},
			{Name: "Artifact directory", Value: strings.TrimSpace(plan.BaseDir)},
			{Name: "Input summary and fingerprints", Value: string(recordJSON)},
		}},
	}
	if strings.TrimSpace(plan.RuntimeRequest) != "" {
		groups = append(groups, AnalysisDetailGroup{Title: "Runtime request", Entries: []AnalysisDetailEntry{{Name: "Complete request", Value: plan.RuntimeRequest}}})
	}
	if strings.TrimSpace(plan.RuntimeResponse) != "" {
		groups = append(groups, AnalysisDetailGroup{Title: "Runtime response", Entries: []AnalysisDetailEntry{{Name: "Complete response", Value: plan.RuntimeResponse}}})
	}
	groups = append(groups, extra...)
	return groups
}

func readTextBestEffort(path string) string {
	data, _ := os.ReadFile(path)
	return strings.TrimSpace(string(data))
}

func AnalysisDetailsPlainText(groups []AnalysisDetailGroup) string {
	var out strings.Builder
	for groupIndex, group := range groups {
		if groupIndex > 0 {
			out.WriteString("\n")
		}
		out.WriteString("[" + strings.TrimSpace(group.Title) + "]\n")
		entries := append([]AnalysisDetailEntry(nil), group.Entries...)
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
		for _, entry := range entries {
			out.WriteString(strings.TrimSpace(entry.Name) + ":\n")
			out.WriteString(strings.TrimSpace(entry.Value) + "\n")
		}
	}
	return strings.TrimSpace(out.String())
}
