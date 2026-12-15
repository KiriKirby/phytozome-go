package tui

import "testing"

func TestOnlineHelpTopicsUseDocumentationCenterURLs(t *testing.T) {
	old := openHelpURL
	defer func() { openHelpURL = old }()
	var got string
	openHelpURL = func(url string) error { got = url; return nil }
	for _, topic := range []string{helpTopicExternalReferences, helpTopicBlastParameters, helpTopicMotifChecker, helpTopicFamilyBlast, helpTopicBlastFilter} {
		got = ""
		if err := openOnlineHelp(topic); err != nil {
			t.Fatalf("openOnlineHelp(%q): %v", topic, err)
		}
		if got == "" {
			t.Fatalf("openOnlineHelp(%q) did not open a URL", topic)
		}
	}
	if err := openColumnReference("gene_locus"); err != nil {
		t.Fatal(err)
	}
	if got != onlineHelpURLs[helpTopicColumnReference]+"#column-gene_locus" {
		t.Fatalf("column URL = %q", got)
	}
}
