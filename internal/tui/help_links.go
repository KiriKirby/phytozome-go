package tui

import (
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
)

const (
	helpTopicExternalReferences = "external-references"
	helpTopicBlastParameters    = "blast-parameters"
	helpTopicMotifChecker       = "motif-checker"
	helpTopicFamilyBlast        = "family-blast"
	helpTopicBlastFilter        = "blast-filter"
	helpTopicColumnReference    = "column-reference"
)

var onlineHelpURLs = map[string]string{
	helpTopicExternalReferences: "https://kirikirby.github.io/phytozome-go/dc/blast-analysis-controls.html",
	helpTopicBlastParameters:    "https://kirikirby.github.io/phytozome-go/dc/blast-parameters.html",
	helpTopicMotifChecker:       "https://kirikirby.github.io/phytozome-go/dc/motif-checker.html",
	helpTopicFamilyBlast:        "https://kirikirby.github.io/phytozome-go/dc/family-merger.html",
	helpTopicBlastFilter:        "https://kirikirby.github.io/phytozome-go/dc/blast-analysis-controls.html",
	helpTopicColumnReference:    "https://kirikirby.github.io/phytozome-go/dc/column-reference.html",
}

func openColumnReference(columnID string) error {
	base := onlineHelpURLs[helpTopicColumnReference]
	if base == "" {
		return fmt.Errorf("online column reference is not mapped")
	}
	columnID = url.PathEscape(columnID)
	if columnID != "" {
		base += "#column-" + columnID
	}
	return openHelpURL(base)
}

var openHelpURL = openURLWithDesktop

func openOnlineHelp(topic string) error {
	url := onlineHelpURLs[topic]
	if url == "" {
		return fmt.Errorf("online help topic %q is not mapped", topic)
	}
	return openHelpURL(url)
}

func openURLWithDesktop(url string) error {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		command = exec.Command("open", url)
	default:
		command = exec.Command("xdg-open", url)
	}
	return command.Start()
}
