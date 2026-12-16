// The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0);
// you may not use this file except in compliance with the License. You may obtain a copy of the License at
// https://opensource.org/license/CPAL-1.0. Software distributed under the License is distributed on an "AS IS"
// basis, WITHOUT WARRANTY OF ANY KIND, either express or implied. The Original Code is phytozome GO. The
// Initial Developer is wangsychn. All portions of the code written by wangsychn are Copyright (c) 2026
// wangsychn. All Rights Reserved. Contributor(s): .

package phytozome

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KiriKirby/phytozome-go/internal/model"
)

func phytozomeJSONClient(payloads ...string) *Client {
	index := 0
	return NewClient(&http.Client{Transport: speciesRoundTripper(func(request *http.Request) (*http.Response, error) {
		if index >= len(payloads) {
			return nil, fmt.Errorf("unexpected request %s %s", request.Method, request.URL)
		}
		payload := payloads[index]
		index++
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(payload)),
			Request:    request,
		}, nil
	})})
}

func TestSubmitBlastAcceptsNumericOrStringWireScalars(t *testing.T) {
	tests := []struct {
		name    string
		payload string
		wantID  string
	}{
		{"numeric", `{"code":201,"job_id":12345,"message":"created"}`, "12345"},
		{"strings", `{"code":"201","job_id":"abc-123","message":"created"}`, "abc-123"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			job, err := phytozomeJSONClient(test.payload).submitPhytozomeRemoteBlast(context.Background(), model.BlastRequest{})
			if err != nil {
				t.Fatal(err)
			}
			if job.JobID != test.wantID {
				t.Fatalf("job ID = %q, want %q", job.JobID, test.wantID)
			}
		})
	}
}

func TestSubmitBlastRejectsMissingOrUnrelatedJobID(t *testing.T) {
	for _, payload := range []string{
		`{"code":201,"job_id":null,"message":"created"}`,
		`{"code":201,"job_id":true,"message":"created"}`,
		`{"code":201,"job_id":{},"message":"created"}`,
	} {
		if _, err := phytozomeJSONClient(payload).submitPhytozomeRemoteBlast(context.Background(), model.BlastRequest{}); err == nil {
			t.Fatalf("SubmitBlast(%s) unexpectedly succeeded", payload)
		}
	}
}

// TestPhytozomeRemoteAndLocalBlastParity is an opt-in integration test because
// it submits a live job and downloads a full Phytozome FASTA. Set
// PHYTOZOME_BLAST_PARITY=1, PHYTOZOME_BLAST_PARITY_SPECIES (JBrowse name),
// PHYTOZOME_BLAST_PARITY_PROTEOME (numeric proteome ID), and
// PHYTOZOME_BLAST_PARITY_SEQUENCE to run it. The test intentionally fails on
// any core result difference; local BLAST+ and Phytozome must be compared rather
// than assumed equivalent.
func TestPhytozomeRemoteAndLocalBlastParity(t *testing.T) {
	if os.Getenv("PHYTOZOME_BLAST_PARITY") != "1" {
		t.Skip("set PHYTOZOME_BLAST_PARITY=1 to run live remote/local comparison")
	}
	proteomeID, err := strconv.Atoi(strings.TrimSpace(os.Getenv("PHYTOZOME_BLAST_PARITY_PROTEOME")))
	if err != nil || proteomeID < 1 {
		t.Fatal("PHYTOZOME_BLAST_PARITY_PROTEOME must be a positive integer")
	}
	species := model.SpeciesCandidate{
		ProteomeID:  proteomeID,
		JBrowseName: strings.TrimSpace(os.Getenv("PHYTOZOME_BLAST_PARITY_SPECIES")),
		GenomeLabel: strings.TrimSpace(os.Getenv("PHYTOZOME_BLAST_PARITY_SPECIES")),
	}
	sequence := strings.TrimSpace(os.Getenv("PHYTOZOME_BLAST_PARITY_SEQUENCE"))
	if species.JBrowseName == "" || sequence == "" {
		t.Fatal("PHYTOZOME_BLAST_PARITY_SPECIES and PHYTOZOME_BLAST_PARITY_SEQUENCE are required")
	}
	program := strings.ToUpper(strings.TrimSpace(os.Getenv("PHYTOZOME_BLAST_PARITY_PROGRAM")))
	if program == "" {
		program = "BLASTP"
	}
	targetType := "proteome"
	if program == "BLASTN" || program == "TBLASTN" {
		targetType = "genome"
	}
	filterQuery := true
	if value := strings.TrimSpace(os.Getenv("PHYTOZOME_BLAST_PARITY_FILTER")); value != "" {
		filterQuery, err = strconv.ParseBool(value)
		if err != nil {
			t.Fatalf("invalid PHYTOZOME_BLAST_PARITY_FILTER: %v", err)
		}
	}
	request := model.BlastRequest{Species: species, Sequence: sequence, Program: program, TargetType: targetType, EValue: "-1", ComparisonMatrix: "BLOSUM62", WordLength: "default", AlignmentsToShow: 100, AllowGaps: true, FilterQuery: filterQuery}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	client := NewClient(nil)
	remoteJob, err := client.submitPhytozomeRemoteBlast(ctx, request)
	if err != nil {
		t.Fatalf("remote Phytozome submission: %v", err)
	}
	remote, err := client.WaitForBlastResults(ctx, remoteJob.JobID, 3*time.Second, 15*time.Minute)
	if err != nil {
		t.Fatalf("remote Phytozome results: %v", err)
	}
	localJob, err := client.submitPhytozomeLocalBlast(ctx, request)
	if err != nil {
		t.Fatalf("local BLAST+ execution: %v", err)
	}
	local, err := client.WaitForBlastResults(ctx, localJob.JobID, time.Second, time.Minute)
	if err != nil {
		t.Fatalf("local BLAST+ results: %v", err)
	}
	if len(remote.Rows) != len(local.Rows) {
		summary := func(rows []model.BlastResultRow) []string {
			out := make([]string, len(rows))
			for i, row := range rows {
				out[i] = fmt.Sprintf("%s e=%s id=%.3f score=%.3f q=%d-%d s=%d-%d len=%d", row.Protein, row.EValue, row.PercentIdentity, row.Bitscore, row.QueryFrom, row.QueryTo, row.TargetFrom, row.TargetTo, row.AlignLength)
			}
			return out
		}
		t.Fatalf("hit row count differs: remote=%d local=%d; remote options=%s; remote rows=%v; local rows=%v", len(remote.Rows), len(local.Rows), remote.UserOptions, summary(remote.Rows), summary(local.Rows))
	}
	for i := range remote.Rows {
		r, l := remote.Rows[i], local.Rows[i]
		if r.Protein != l.Protein || r.EValue != l.EValue || r.Bitscore != l.Bitscore || r.PercentIdentity != l.PercentIdentity || r.QueryFrom != l.QueryFrom || r.QueryTo != l.QueryTo || r.TargetFrom != l.TargetFrom || r.TargetTo != l.TargetTo || r.AlignLength != l.AlignLength || r.Gaps != l.Gaps || r.Identical != l.Identical {
			t.Fatalf("BLAST results differ at row %d: remote=%s e=%s identity=%.4f bitscore=%.4f q=%d-%d s=%d-%d length=%d gaps=%d identical=%d; local=%s e=%s identity=%.4f bitscore=%.4f q=%d-%d s=%d-%d length=%d gaps=%d identical=%d; database XML fields remote=%v local=%v", i+1, r.Protein, r.EValue, r.PercentIdentity, r.Bitscore, r.QueryFrom, r.QueryTo, r.TargetFrom, r.TargetTo, r.AlignLength, r.Gaps, r.Identical, l.Protein, l.EValue, l.PercentIdentity, l.Bitscore, l.QueryFrom, l.QueryTo, l.TargetFrom, l.TargetTo, l.AlignLength, l.Gaps, l.Identical, blastXMLDatabaseFields(remote.RawXML), blastXMLDatabaseFields(local.RawXML))
		}
	}
}

func blastXMLDatabaseFields(raw string) map[string]string {
	fields := map[string]string{}
	for _, tag := range []string{"BlastOutput_db-len", "BlastOutput_db-num"} {
		open, close := "<"+tag+">", "</"+tag+">"
		start := strings.Index(raw, open)
		if start < 0 {
			continue
		}
		start += len(open)
		end := strings.Index(raw[start:], close)
		if end >= 0 {
			fields[tag] = raw[start : start+end]
		}
	}
	return fields
}

func TestPhytozomeLocalNucleotideFileSelectionFollowsTargetType(t *testing.T) {
	cases := []struct {
		name, program, target string
		want                  bool
	}{
		{"assembly.fa.gz", "blastn", "genome", true},
		{"genes.cds.fa.gz", "blastn", "genome", false},
		{"genes.transcripts.fa.gz", "tblastn", "genome", false},
		{"genes.cds.fa.gz", "tblastn", "genome", false},
		{"genes.cds.fa.gz", "tblastn", "cds", true},
		{"genes.transcripts.fa.gz", "blastn", "transcript", true},
		{"genes.protein.fa.gz", "blastn", "genome", false},
	}
	for _, test := range cases {
		if got := phytozomeNucleotideFile(test.name, test.program, test.target); got != test.want {
			t.Errorf("phytozomeNucleotideFile(%q, %q, %q) = %v; want %v", test.name, test.program, test.target, got, test.want)
		}
	}
}

func TestPhytozomeFASTASelectionMatchesProteomeAndRequestedGenome(t *testing.T) {
	if got := phytozomeFASTAURLScore("https://example.test/Athaliana_447.protein.fa.gz", "blastp", "proteome"); got <= phytozomeFASTAURLScore("https://example.test/Athaliana_447.protein_primaryTranscriptOnly.fa.gz", "blastp", "proteome") {
		t.Fatalf("complete protein FASTA should be preferred (score %d)", got)
	}
	if got := phytozomeFASTAURLScore("https://example.test/Athaliana_447.fa.gz", "tblastn", "genome"); got <= phytozomeFASTAURLScore("https://example.test/Athaliana_447.cds.fa.gz", "tblastn", "genome") {
		t.Fatalf("genome FASTA should be preferred for genome-target searches (score %d)", got)
	}
}

func TestPhytozomeLocalEValueUsesRemoteDefault(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{"-1", "0.1"}, {"", "0.1"}, {"1e-5", "1e-5"}, {"10", "10"},
	} {
		if got := phytozomeLocalEValue(test.input); got != test.want {
			t.Errorf("phytozomeLocalEValue(%q) = %q; want %q", test.input, got, test.want)
		}
	}
}

func TestPhytozomeLocalWordLengthMatchesRemoteDefault(t *testing.T) {
	for _, test := range []struct{ input, program, want string }{
		{"default", "blastn", "7"}, {"0", "blastn", "7"}, {"", "blastp", ""}, {"11", "blastn", "11"},
	} {
		if got := phytozomeLocalWordLength(test.input, test.program); got != test.want {
			t.Errorf("phytozomeLocalWordLength(%q, %q) = %q; want %q", test.input, test.program, got, test.want)
		}
	}
}

func TestParseCurrentPhytozomeFASTAHeaderAndBLASTXMLColumns(t *testing.T) {
	const rawXML = `<BlastOutput><BlastOutput_program>blastp</BlastOutput_program><BlastOutput_query-def>query</BlastOutput_query-def><BlastOutput_query-len>8</BlastOutput_query-len><BlastOutput_iterations><Iteration><Iteration_query-def>query</Iteration_query-def><Iteration_query-len>8</Iteration_query-len><Iteration_hits><Hit><Hit_num>1</Hit_num><Hit_def>ATCG00500.1 pacid=37375748 transcript=ATCG00500.1 locus=ATCG00500 ID=ATCG00500.1.Araport11.447 annot-version=Araport11</Hit_def><Hit_accession>ATCG00500.1</Hit_accession><Hit_len>488</Hit_len><Hit_hsps><Hsp><Hsp_num>1</Hsp_num><Hsp_bit-score>25.5</Hsp_bit-score><Hsp_evalue>1e-6</Hsp_evalue><Hsp_query-from>1</Hsp_query-from><Hsp_query-to>8</Hsp_query-to><Hsp_hit-from>10</Hsp_hit-from><Hsp_hit-to>17</Hsp_hit-to><Hsp_identity>4</Hsp_identity><Hsp_positive>5</Hsp_positive><Hsp_gaps>2</Hsp_gaps><Hsp_align-len>8</Hsp_align-len><Hsp_qseq>AC--DEFG</Hsp_qseq><Hsp_hseq>ATGGDEFA</Hsp_hseq></Hsp></Hit_hsps></Hit></Iteration_hits></Iteration></BlastOutput_iterations></BlastOutput>`
	rows, err := parseBlastRows(rawXML)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("parsed %d rows, want 1", len(rows))
	}
	row := rows[0]
	if row.Species != "" {
		// The selected release's canonical species label is supplied by
		// workflow preparation; the parser must never treat key/value metadata
		// as that label.
		t.Fatalf("FASTA metadata was used as a species label: %q", row.Species)
	}
	if row.Protein != "ATCG00500.1" || row.SequenceID != "ATCG00500.1" || row.TranscriptID != "ATCG00500.1" {
		t.Fatalf("current FASTA identifiers were not mapped: %#v", row)
	}
	meta := parseHitDefinition(row.Defline)
	if meta.GeneID != "ATCG00500" || meta.TargetID != 447 {
		t.Fatalf("current FASTA gene/release metadata = %#v", meta)
	}
	if row.TargetLength != 488 || row.QueryLength != 8 || row.AlignLength != 8 || row.Mismatches != 2 || row.GapOpenings != 1 || row.Gaps != 2 {
		t.Fatalf("BLAST metric columns were not mapped: %#v", row)
	}
	if got := phytozomeGeneReportURL("Athaliana_Araport11", meta.GeneID); got != "https://phytozome-next.jgi.doe.gov/report/gene/Athaliana_Araport11/ATCG00500" {
		t.Fatalf("gene report URL = %q", got)
	}
}

func TestParseLegacyPhytozomeBlastHitDefinition(t *testing.T) {
	meta := parseHitDefinition("Athaliana__Araport11|447|ATCG00500.1|ATCG00500.1|acetyl-CoA carboxylase")
	if meta.SpeciesLabel != "Athaliana.Araport11" || meta.JBrowseName != "Athaliana__Araport11" || meta.TargetID != 447 || meta.SequenceID != "ATCG00500.1" || meta.TranscriptID != "ATCG00500.1" || meta.Defline != "acetyl-CoA carboxylase" {
		t.Fatalf("legacy Phytozome header no longer parses: %#v", meta)
	}
}

func TestParseCurrentPhytozomeHeaderWithoutLeadingAccession(t *testing.T) {
	meta := parseHitDefinition("pacid=37375748 transcript=ATCG00500.1 locus=ATCG00500 ID=ATCG00500.1.Araport11.447 annot-version=Araport11")
	if meta.SequenceID != "pacid=37375748" || meta.TranscriptID != "ATCG00500.1" || meta.GeneID != "ATCG00500" || meta.TargetID != 447 {
		t.Fatalf("unexpected key/value header parse: %#v", meta)
	}
	// BLAST XML may keep the primary accession in Hit_accession while Hit_def
	// contains only its description. parseBlastRows fills that sequence field.
	if got := parseBlastHitSequenceID(meta, "ATCG00500.1"); got != "ATCG00500.1" {
		t.Fatalf("sequence ID fallback = %q", got)
	}
}

func TestNormalizePhytozomeGenomeHitIDMatchesRemoteConvention(t *testing.T) {
	row := normalizePhytozomeGenomeHitID(model.BlastResultRow{TargetID: 447, Protein: "ChrC", SubjectID: "ChrC", SequenceID: "ChrC", TranscriptID: "ChrC"})
	for name, got := range map[string]string{"protein": row.Protein, "subject": row.SubjectID, "sequence": row.SequenceID, "transcript": row.TranscriptID} {
		if got != "ChrC_447" {
			t.Errorf("%s ID = %q; want ChrC_447", name, got)
		}
	}
	unchanged := normalizePhytozomeGenomeHitID(model.BlastResultRow{TargetID: 447, Protein: "ChrC_447"})
	if unchanged.Protein != "ChrC_447" {
		t.Fatalf("already normalized ID changed to %q", unchanged.Protein)
	}
}

func TestPhytozomeFASTAURLResolutionLive(t *testing.T) {
	if os.Getenv("PHYTOZOME_FASTA_RESOLUTION_LIVE") != "1" {
		t.Skip("set PHYTOZOME_FASTA_RESOLUTION_LIVE=1 to check the live public Phytozome bundle")
	}
	client := NewClient(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	got, err := client.phytozomeBlastFASTAURL(ctx, model.SpeciesCandidate{ProteomeID: 447, JBrowseName: "Athaliana_Araport11", GenomeLabel: "Arabidopsis thaliana Araport11"}, "blastp", "proteome")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(got, "/Athaliana_447_Araport11.protein.fa.gz") {
		t.Fatalf("resolved Phytozome FASTA URL %q does not match the selected release protein set", got)
	}
}

func TestPhytozomeFASTAURLUsesBundleShortNameForRealJBrowseName(t *testing.T) {
	requested := ""
	client := NewClient(&http.Client{Transport: speciesRoundTripper(func(request *http.Request) (*http.Response, error) {
		requested = request.URL.String()
		if request.URL.Path != "/cfs/plant/phytozome_bundle/Athaliana/" {
			return &http.Response{StatusCode: http.StatusNotFound, Status: "404 Not Found", Body: io.NopCloser(strings.NewReader("not found")), Request: request}, nil
		}
		listing := `<a href="Athaliana_167_TAIR10.protein.fa.gz">protein</a>`
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(strings.NewReader(listing)), Request: request}, nil
	})})
	var record targetRecord
	record.ProteomeID = 167
	record.Attributes.JBrowseName = "Athaliana_TAIR10"
	record.BundleFolder = "Athaliana"
	client.targetRecordsCache[record.Attributes.JBrowseName] = record

	got, err := client.phytozomeBlastFASTAURL(context.Background(), model.SpeciesCandidate{ProteomeID: 167, JBrowseName: "Athaliana_TAIR10", GenomeLabel: "Arabidopsis thaliana TAIR10"}, "blastp", "proteome")
	if err != nil {
		t.Fatal(err)
	}
	if requested != "https://portal.nersc.gov/cfs/plant/phytozome_bundle/Athaliana/" {
		t.Fatalf("listing request = %q; should use the SPA shortName bundle folder", requested)
	}
	if got != "https://portal.nersc.gov/cfs/plant/phytozome_bundle/Athaliana/Athaliana_167_TAIR10.protein.fa.gz" {
		t.Fatalf("resolved FASTA URL = %q", got)
	}
}

func TestPhytozomeFASTAURLMatchesNormalizedReleaseFilename(t *testing.T) {
	client := NewClient(&http.Client{Transport: speciesRoundTripper(func(request *http.Request) (*http.Response, error) {
		listing := `<a href="Ntabacumvar_NtaSR1_945_v1.0.protein.fa.gz">protein</a>`
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(strings.NewReader(listing)), Request: request}, nil
	})})
	var record targetRecord
	record.ProteomeID = 945
	record.Attributes.JBrowseName = "Ntabacumvar_NtaSR1_v1_0"
	record.BundleFolder = "NtabacumvarNtaSR1"
	client.targetRecordsCache[record.Attributes.JBrowseName] = record

	got, err := client.phytozomeBlastFASTAURL(context.Background(), model.SpeciesCandidate{
		ProteomeID: 945, JBrowseName: "Ntabacumvar_NtaSR1_v1_0", GenomeLabel: "Nicotiana tabacum var. NtaSR1 v1.0",
	}, "blastp", "proteome")
	if err != nil {
		t.Fatal(err)
	}
	want := "https://portal.nersc.gov/cfs/plant/phytozome_bundle/NtabacumvarNtaSR1/Ntabacumvar_NtaSR1_945_v1.0.protein.fa.gz"
	if got != want {
		t.Fatalf("resolved FASTA URL = %q, want %q", got, want)
	}
}

func TestWaitForBlastResultsAcceptsJobIDAndCodeScalarVariants(t *testing.T) {
	client := phytozomeJSONClient(
		`{"code":202,"job_id":12345,"message":"pending","data":{}}`,
		`{"code":"200","job_id":"12345","message":"done","data":{"userOptions":"{}","results":"<BlastOutput></BlastOutput>","hash":"hash","zuid":"zuid"}}`,
	)
	result, err := client.WaitForBlastResults(context.Background(), "12345", time.Millisecond, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if result.JobID != "12345" || result.Hash != "hash" || result.ZUID != "zuid" {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestFetchBlastResultRejectsMismatchedJobID(t *testing.T) {
	client := phytozomeJSONClient(`{"code":200,"job_id":54321,"message":"done","data":{"results":"<BlastOutput></BlastOutput>"}}`)
	if _, _, err := client.fetchBlastResult(context.Background(), "12345"); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("mismatched job ID error = %v", err)
	}
}

func TestSpecificIdentifierVariants(t *testing.T) {
	got := specificIdentifierVariants("At2g37040")
	want := []string{"At2g37040", "AT2G37040", "at2g37040"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected variants: got %v want %v", got, want)
	}
}

func TestSpecificIdentifierVariantsDeduplicates(t *testing.T) {
	got := specificIdentifierVariants("AT2G37040")
	want := []string{"AT2G37040", "at2g37040"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected variants: got %v want %v", got, want)
	}
}

func TestApplyPhytozomeQueryLabelsKeepsRawAliasFields(t *testing.T) {
	var source model.QuerySequenceSource
	applyPhytozomeQueryLabels(&source, geneRecord{
		Symbols:  []string{"PAL4", "PAL4"},
		Synonyms: []string{"ATPAL4"},
	})
	if source.LabelName != "" {
		t.Fatalf("unexpected precomputed label: %q", source.LabelName)
	}
	if source.Aliases != "" {
		t.Fatalf("unexpected aliases: %q", source.Aliases)
	}
	if source.Symbols != "PAL4" {
		t.Fatalf("unexpected symbols: %q", source.Symbols)
	}
	if source.Synonyms != "ATPAL4" {
		t.Fatalf("unexpected synonyms: %q", source.Synonyms)
	}
}

func TestPhytozomeGeneReportKeywordParsesURL(t *testing.T) {
	reportType, identifier, ok := phytozomeGeneReportKeyword("https://phytozome-next.jgi.doe.gov/report/gene/Athaliana_TAIR10/AT3G10340")
	if !ok {
		t.Fatal("expected Phytozome gene report URL to parse")
	}
	if reportType != "gene" || identifier != "AT3G10340" {
		t.Fatalf("unexpected parsed values: reportType=%q identifier=%q", reportType, identifier)
	}
}

func TestPhytozomeGeneReportKeywordParsesURLWithoutScheme(t *testing.T) {
	reportType, identifier, ok := phytozomeGeneReportKeyword("phytozome-next.jgi.doe.gov/report/transcript/Athaliana_TAIR10/AT3G10340.1")
	if !ok {
		t.Fatal("expected Phytozome transcript report URL without scheme to parse")
	}
	if reportType != "transcript" || identifier != "AT3G10340.1" {
		t.Fatalf("unexpected parsed values: reportType=%q identifier=%q", reportType, identifier)
	}
}

func TestPhytozomeGeneReportKeywordParsesProteinURL(t *testing.T) {
	reportType, identifier, ok := phytozomeGeneReportKeyword("https://phytozome-next.jgi.doe.gov/report/protein/S_polyrhiza_v2/Spipo15G0028500")
	if !ok {
		t.Fatal("expected Phytozome protein report URL to parse")
	}
	if reportType != "protein" || identifier != "Spipo15G0028500" {
		t.Fatalf("unexpected parsed values: reportType=%q identifier=%q", reportType, identifier)
	}
}

func TestPhytozomeKeywordReplayLiveBySearchType(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping network-backed phytozome keyword replay in short mode")
	}
	if os.Getenv("PHYTOZOME_LIVE_REPLAY") == "" {
		t.Skip("set PHYTOZOME_LIVE_REPLAY=1 to run live phytozome keyword replay")
	}

	client := NewClient(http.DefaultClient)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	species := model.SpeciesCandidate{
		ProteomeID:  323,
		JBrowseName: "Osativa_v7_0",
		GenomeLabel: "Oryza sativa v7.0",
	}

	tests := []struct {
		name           string
		term           string
		wantSearchType string
		minRows        int
	}{
		{
			name:           "report-url-gene",
			term:           "https://phytozome-next.jgi.doe.gov/report/gene/Osativa_v7_0/LOC_Os05g25640",
			wantSearchType: "report URL",
			minRows:        1,
		},
		{
			name:           "rice-locus",
			term:           "LOC_Os05g25640",
			wantSearchType: "Phytozome identifier",
			minRows:        1,
		},
		{
			name:           "rice-locus-case-insensitive",
			term:           "loc_os05g25640",
			wantSearchType: "Phytozome identifier",
			minRows:        1,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			rows, err := client.SearchKeywordRows(ctx, species, tt.term)
			if err != nil {
				t.Fatalf("SearchKeywordRows(%q): %v", tt.term, err)
			}
			if len(rows) < tt.minRows {
				t.Fatalf("SearchKeywordRows(%q) rows=%d, want >= %d", tt.term, len(rows), tt.minRows)
			}
			if rows[0].SearchType != tt.wantSearchType {
				t.Fatalf("SearchKeywordRows(%q) searchType=%q, want %q", tt.term, rows[0].SearchType, tt.wantSearchType)
			}
		})
	}
}

func TestPhytozomeKeywordWideReplayLive(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping network-backed phytozome wide replay in short mode")
	}
	if os.Getenv("PHYTOZOME_LIVE_REPLAY") == "" {
		t.Skip("set PHYTOZOME_LIVE_REPLAY=1 to run live phytozome wide replay")
	}

	client := NewClient(http.DefaultClient)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	species := model.SpeciesCandidate{
		ProteomeID:  323,
		JBrowseName: "Osativa_v7_0",
		GenomeLabel: "Oryza sativa v7.0",
	}

	rows, err := client.SearchKeywordRowsWide(ctx, species, "4cl web style")
	if err != nil {
		t.Fatalf("SearchKeywordRowsWide: %v", err)
	}
	if len(rows) == 0 {
		t.Fatal("SearchKeywordRowsWide returned no rows")
	}
	if rows[0].SearchType != "wide search" {
		t.Fatalf("wide search type = %q, want wide search", rows[0].SearchType)
	}

	mixed, err := client.SearchKeywordRows(ctx, species, "4cl web style")
	if err != nil {
		t.Fatalf("SearchKeywordRows mixed wide case: %v", err)
	}
	if len(mixed) == 0 {
		t.Fatal("SearchKeywordRows returned no wide-fallback rows")
	}
	if !strings.Contains(strings.ToLower(mixed[0].SearchType), "wide search") && mixed[0].SearchType != "keyword" {
		t.Fatalf("mixed wide replay should be keyword or explicit wide-related type, got %q", mixed[0].SearchType)
	}
}

func TestPhytozomeKeywordReplayLiveNoHardcodedRiceAliasRedirects(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping network-backed phytozome 4CL replay in short mode")
	}
	if os.Getenv("PHYTOZOME_LIVE_REPLAY") == "" {
		t.Skip("set PHYTOZOME_LIVE_REPLAY=1 to run live phytozome 4CL replay")
	}

	client := NewClient(http.DefaultClient)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	species := model.SpeciesCandidate{
		ProteomeID:  323,
		JBrowseName: "Osativa_v7_0",
		GenomeLabel: "Oryza sativa v7.0",
	}

	for _, term := range []string{"Os4CL1", "os4cl1", "OsC4H1", "CYP73A38"} {
		rows, err := client.SearchKeywordRows(ctx, species, term)
		if err != nil {
			t.Fatalf("SearchKeywordRows(%q): %v", term, err)
		}
		for _, row := range rows {
			lowerType := strings.ToLower(row.SearchType)
			if strings.Contains(lowerType, "rice") || strings.Contains(lowerType, "cyp73") || strings.Contains(lowerType, "refseq") {
				t.Fatalf("SearchKeywordRows(%q) used removed hardcoded search type: %#v", term, row)
			}
		}
	}
}
