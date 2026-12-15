// The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0);
// you may not use this file except in compliance with the License. You may obtain a copy of the License at
// https://opensource.org/license/CPAL-1.0. Software distributed under the License is distributed on an "AS IS"
// basis, WITHOUT WARRANTY OF ANY KIND, either express or implied. The Original Code is phytozome GO. The
// Initial Developer is wangsychn. All portions of the code written by wangsychn are Copyright (c) 2026
// wangsychn. All Rights Reserved. Contributor(s): .

package phytozome

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestTargetRecordAcceptsNumericOrStringIdentifiers(t *testing.T) {
	for _, payload := range []string{
		`{"attributes":{"jbrowseName":"Athaliana_TAIR10","shortName":"Athaliana"},"name":"Arabidopsis","proteomeId":447,"taxId":"3702"}`,
		`{"attributes":{"jbrowseName":"Athaliana_TAIR10","shortName":"Athaliana"},"name":"Arabidopsis","proteomeId":"447","taxId":3702}`,
	} {
		var target targetRecord
		if err := json.Unmarshal([]byte(payload), &target); err != nil {
			t.Fatalf("Unmarshal(%s): %v", payload, err)
		}
		if target.ProteomeID != 447 || target.TaxID != "3702" || target.BundleFolder != "Athaliana" {
			t.Fatalf("unexpected target: %#v", target)
		}
	}
}

type speciesRoundTripper func(*http.Request) (*http.Response, error)

func (fn speciesRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func TestFetchReleaseDatesAcceptsLegacyHTMLFallback(t *testing.T) {
	client := NewClient(&http.Client{Transport: speciesRoundTripper(func(request *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`<html><table><tr><td><a href="/info/Athaliana_TAIR10">Arabidopsis</a></td><td>thale cress</td><td>Jan 1, 2026</td></tr></table></html>`)),
		}, nil
	})})

	dates, err := client.fetchReleaseDates(context.Background())
	if err != nil {
		t.Fatalf("fetchReleaseDates returned error for HTML fallback: %v", err)
	}
	if got := dates["Athaliana_TAIR10"]; got != "Jan 1, 2026" {
		t.Fatalf("release date = %q, want HTML table date", got)
	}
}

func TestDownloadCatalogSupportsRenamedEmbeddedVariables(t *testing.T) {
	page := []byte(`
<script>
window.PHYTOZOME_BUNDLE_BASE = "https://portal.example.test/cfs/plant/phytozome_bundle/";
const ORGANISM_CATALOG = [["Arabidopsis thaliana TAIR10", "TAIR9", "TAIR10", "Athaliana"]];
</script>`)
	base, entries, err := extractDownloadCatalog(page)
	if err != nil {
		t.Fatalf("extractDownloadCatalog returned error: %v", err)
	}
	if base.String() != "https://portal.example.test/cfs/plant/phytozome_bundle/" {
		t.Fatalf("base = %q", base)
	}
	if len(entries) != 1 || entries[0].Folder != "Athaliana" || entries[0].Annotation != "TAIR10" {
		t.Fatalf("unexpected catalogue entries: %#v", entries)
	}
}

func TestDownloadCatalogFallsBackToBundleURLLiteral(t *testing.T) {
	page := []byte(`
<script>
const CATALOG = [["Oryza sativa v7", "v7", "v7", "Osativa"]];
const downloadRoot = "https://portal.example.test/cfs/plant/phytozome_bundle/";
</script>`)
	base, entries, err := extractDownloadCatalog(page)
	if err != nil {
		t.Fatalf("extractDownloadCatalog returned error: %v", err)
	}
	if base.Host != "portal.example.test" || len(entries) != 1 || entries[0].Folder != "Osativa" {
		t.Fatalf("unexpected fallback parse: base=%q entries=%#v", base, entries)
	}
}

func TestFetchTargetRecordsUsesDownloadCatalogWhenSPAIsUnavailable(t *testing.T) {
	page := `<html><script>
var BASE = "https://portal.example.test/cfs/plant/phytozome_bundle/";
var DATA = [["Arabidopsis thaliana TAIR10", "TAIR9", "TAIR10", "Athaliana"], ["Oryza sativa v7", "v7", "v7", "Osativa"]];
</script></html>`
	client := NewClient(&http.Client{Transport: speciesRoundTripper(func(request *http.Request) (*http.Response, error) {
		body := ""
		switch request.URL.Host + request.URL.Path {
		case "phytozome-next.jgi.doe.gov/":
			body = page
		case "portal.example.test/cfs/plant/phytozome_bundle/Athaliana/":
			body = `<a href="Athaliana_167_TAIR10.gene.gff3.gz">GFF</a>`
		case "portal.example.test/cfs/plant/phytozome_bundle/Osativa/":
			body = `<a href="Osativa_323_v7.protein.fa.gz">protein</a>`
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Status: "404 Not Found", Header: make(http.Header), Body: io.NopCloser(strings.NewReader("missing"))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})})

	targets, err := client.fetchTargetRecords(context.Background())
	if err != nil {
		t.Fatalf("fetchTargetRecords returned error: %v", err)
	}
	candidates := candidatesFromTargets(targets, nil)
	if len(candidates) != 2 {
		t.Fatalf("candidate count = %d, targets=%#v", len(candidates), targets)
	}
	if candidates[0].ProteomeID != 167 || candidates[1].ProteomeID != 323 {
		t.Fatalf("unexpected candidates: %#v", candidates)
	}
}

func TestFetchSpeciesCandidatesLiveWhenRequested(t *testing.T) {
	if os.Getenv("PHYTOZOME_GO_LIVE_SPECIES_TEST") != "1" {
		t.Skip("set PHYTOZOME_GO_LIVE_SPECIES_TEST=1 to check the current Phytozome source")
	}
	candidates, err := NewClient(nil).FetchSpeciesCandidates(context.Background())
	if err != nil {
		t.Fatalf("fetch live Phytozome candidates: %v", err)
	}
	if len(candidates) < 100 {
		t.Fatalf("live candidates = %d, want at least 100", len(candidates))
	}
}

func TestParseSpeciesCandidates(t *testing.T) {
	html := `
<table>
  <tbody>
    <tr>
      <td><a href="/info/Taestivumcv_ChineseSpring_v2_1">Triticum aestivum cv. Chinese Spring v2.1</a></td>
      <td>bread wheat</td>
      <td>Sep 29, 2022</td>
    </tr>
    <tr>
      <td><a href="/info/Spolyrhiza_v2">S. polyrhiza v2</a></td>
      <td>greater duckweed</td>
      <td>Jan 1, 2020</td>
    </tr>
  </tbody>
</table>`

	targets := map[string]targetRecord{
		"Taestivumcv_ChineseSpring_v2_1": {
			ProteomeID: 725,
			Attributes: struct {
				CommonName     string `json:"commonName"`
				DisplayName    string `json:"displayName"`
				DisplayVersion string `json:"displayVersion"`
				JBrowseName    string `json:"jbrowseName"`
			}{
				CommonName:     "bread wheat",
				DisplayName:    "Triticum aestivum cv. Chinese Spring",
				DisplayVersion: "v2.1",
				JBrowseName:    "Taestivumcv_ChineseSpring_v2_1",
			},
		},
		"Spolyrhiza_v2": {
			ProteomeID: 123,
			Attributes: struct {
				CommonName     string `json:"commonName"`
				DisplayName    string `json:"displayName"`
				DisplayVersion string `json:"displayVersion"`
				JBrowseName    string `json:"jbrowseName"`
			}{
				CommonName:     "greater duckweed",
				DisplayName:    "Spirodela polyrhiza",
				DisplayVersion: "v2",
				JBrowseName:    "Spolyrhiza_v2",
			},
		},
	}

	candidates := parseSpeciesCandidates(html, targets)
	if len(candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(candidates))
	}

	if candidates[0].JBrowseName != "Spolyrhiza_v2" {
		t.Fatalf("expected alphabetical sort to place Spolyrhiza_v2 first, got %q", candidates[0].JBrowseName)
	}

	if candidates[1].JBrowseName != "Taestivumcv_ChineseSpring_v2_1" {
		t.Fatalf("unexpected second jbrowse name: %q", candidates[1].JBrowseName)
	}

	if candidates[1].CommonName != "bread wheat" {
		t.Fatalf("unexpected common name: %q", candidates[1].CommonName)
	}

	if candidates[1].ProteomeID != 725 {
		t.Fatalf("unexpected proteome id: %d", candidates[1].ProteomeID)
	}

	if candidates[0].SearchAlias != "Spirodela polyrhiza v2" {
		t.Fatalf("unexpected search alias: %q", candidates[0].SearchAlias)
	}
}

func TestFilterSpeciesCandidates(t *testing.T) {
	targets := map[string]targetRecord{
		"Taestivumcv_ChineseSpring_v2_1": {
			ProteomeID: 725,
			Attributes: struct {
				CommonName     string `json:"commonName"`
				DisplayName    string `json:"displayName"`
				DisplayVersion string `json:"displayVersion"`
				JBrowseName    string `json:"jbrowseName"`
			}{
				CommonName:     "bread wheat",
				DisplayName:    "Triticum aestivum cv. Chinese Spring",
				DisplayVersion: "v2.1",
				JBrowseName:    "Taestivumcv_ChineseSpring_v2_1",
			},
		},
		"Spolyrhiza_v2": {
			ProteomeID: 123,
			Attributes: struct {
				CommonName     string `json:"commonName"`
				DisplayName    string `json:"displayName"`
				DisplayVersion string `json:"displayVersion"`
				JBrowseName    string `json:"jbrowseName"`
			}{
				CommonName:     "greater duckweed",
				DisplayName:    "Spirodela polyrhiza",
				DisplayVersion: "v2",
				JBrowseName:    "Spolyrhiza_v2",
			},
		},
	}

	candidates := parseSpeciesCandidates(`
<tr><td><a href="/info/Taestivumcv_ChineseSpring_v2_1">Triticum aestivum cv. Chinese Spring v2.1</a></td><td>bread wheat</td><td>Sep 29, 2022</td></tr>
<tr><td><a href="/info/Spolyrhiza_v2">S. polyrhiza v2</a></td><td>greater duckweed</td><td>Jan 1, 2020</td></tr>`, targets)

	filtered := FilterSpeciesCandidates(candidates, "wheat")
	if len(filtered) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(filtered))
	}

	if filtered[0].JBrowseName != "Taestivumcv_ChineseSpring_v2_1" {
		t.Fatalf("unexpected filtered jbrowse name: %q", filtered[0].JBrowseName)
	}

	filtered = FilterSpeciesCandidates(candidates, "spirodela")
	if len(filtered) != 1 {
		t.Fatalf("expected 1 candidate for spirodela, got %d", len(filtered))
	}

	if filtered[0].JBrowseName != "Spolyrhiza_v2" {
		t.Fatalf("unexpected filtered jbrowse name for spirodela: %q", filtered[0].JBrowseName)
	}

	filtered = FilterSpeciesCandidates(candidates, "spirodela polyrhiza v2")
	if len(filtered) != 1 {
		t.Fatalf("expected 1 candidate for full spirodela name, got %d", len(filtered))
	}

	filtered = FilterSpeciesCandidates(candidates, "spiro")
	if len(filtered) != 1 {
		t.Fatalf("expected 1 candidate for spiro prefix, got %d", len(filtered))
	}
}

func TestExtractBundleScriptURLs(t *testing.T) {
	homePage := []byte(`
<html><body>
<script src="/vendors-abc.js"></script>
<script src="/main-abc.js"></script>
<script src="/archaeopteryx-abc.js"></script>
</body></html>`)

	got, err := extractBundleScriptURLs(homePage)
	if err != nil {
		t.Fatalf("extractBundleScriptURLs returned error: %v", err)
	}

	want := []string{
		"https://phytozome-next.jgi.doe.gov/main-abc.js",
		"https://phytozome-next.jgi.doe.gov/archaeopteryx-abc.js",
		"https://phytozome-next.jgi.doe.gov/vendors-abc.js",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected script urls: got %v want %v", got, want)
	}
}

func TestExtractTargetRecordsFallsBackToJSONObjectScan(t *testing.T) {
	bundle := []byte(`window.x={"name":"Arabidopsis thaliana","taxId":"3702","proteomeId":167,"attributes":{"jbrowseName":"Athaliana_TAIR10","displayName":"Arabidopsis thaliana","displayVersion":"TAIR10","commonName":"thale cress"}};`)

	targets, err := extractTargetRecords(bundle)
	if err != nil {
		t.Fatalf("extractTargetRecords returned error: %v", err)
	}

	target, ok := targets["Athaliana_TAIR10"]
	if !ok {
		t.Fatalf("expected Athaliana_TAIR10 in targets: %v", targets)
	}
	if target.ProteomeID != 167 {
		t.Fatalf("unexpected proteome id: %d", target.ProteomeID)
	}
	if target.Attributes.DisplayVersion != "TAIR10" {
		t.Fatalf("unexpected display version: %q", target.Attributes.DisplayVersion)
	}
}

func TestFindMatchingJSONObjectEndHandlesBracesInStrings(t *testing.T) {
	value := []byte(`{"a":"{x}","b":{"c":"d"}} trailing`)
	end, ok := findMatchingJSONObjectEnd(value, 0)
	if !ok {
		t.Fatalf("expected to find matching object end")
	}
	if got := string(value[:end+1]); got != `{"a":"{x}","b":{"c":"d"}}` {
		t.Fatalf("unexpected object slice: %q", got)
	}
}

func TestCandidatesFromTargetsIncludeNonOverviewSpecies(t *testing.T) {
	targets := map[string]targetRecord{
		"Spolyrhiza_v2": {
			ProteomeID: 290,
			Name:       "Spirodela polyrhiza",
			Attributes: struct {
				CommonName     string `json:"commonName"`
				DisplayName    string `json:"displayName"`
				DisplayVersion string `json:"displayVersion"`
				JBrowseName    string `json:"jbrowseName"`
			}{
				CommonName:     "greater duckweed",
				DisplayName:    "Spirodela polyrhiza",
				DisplayVersion: "v2",
				JBrowseName:    "Spolyrhiza_v2",
			},
		},
	}

	candidates := candidatesFromTargets(targets, map[string]string{})
	if len(candidates) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(candidates))
	}

	if candidates[0].JBrowseName != "Spolyrhiza_v2" {
		t.Fatalf("unexpected jbrowse name: %q", candidates[0].JBrowseName)
	}

	if candidates[0].DisplayLabel() != "Spirodela polyrhiza v2 (greater duckweed)" {
		t.Fatalf("unexpected display label: %q", candidates[0].DisplayLabel())
	}
}

func TestBlastResultsPending(t *testing.T) {
	if !blastResultsPending(500, "Couldn't find those results, or they're incomplete.") {
		t.Fatalf("expected incomplete 500 to be treated as pending")
	}
	if !blastResultsPending(202, "pending") {
		t.Fatalf("expected 202 to be treated as pending")
	}
	if blastResultsPending(500, "server exploded") {
		t.Fatalf("unexpected generic 500 treated as pending")
	}
}
