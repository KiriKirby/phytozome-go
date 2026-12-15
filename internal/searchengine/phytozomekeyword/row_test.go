package phytozomekeyword

import (
	"encoding/json"
	"testing"

	"github.com/KiriKirby/phytozome-go/internal/model"
)

func TestBuildKeywordResultRowPopulatesProteinID(t *testing.T) {
	gene := GeneRecord{
		PrimaryIdentifier: "LOC_Os08g14760",
		Symbols:           []string{"Os4CL1"},
		Organism: GeneOrganismInfo{
			OrganismName:      "Oryza sativa",
			AnnotationVersion: "v7.0",
			Proteome:          323,
		},
		Transcripts: []GeneTranscript{{
			Protein:             "XP_015650724.1",
			PrimaryIdentifier:   "LOC_Os08g14760.1",
			SecondaryIdentifier: "PAC:1",
			IsPrimary:           "1",
		}},
	}

	row, err := buildKeywordResultRow("Os4CL1", SearchTypeKeyword, model.SpeciesCandidate{ProteomeID: 323, JBrowseName: "Osativa_v7_0"}, gene)
	if err != nil {
		t.Fatalf("buildKeywordResultRow returned error: %v", err)
	}
	if row.ProteinID != "XP_015650724.1" {
		t.Fatalf("protein id = %q, want XP_015650724.1", row.ProteinID)
	}
}

func TestBuildKeywordResultRowMapsCurrentPhytozomeGeneAPISchema(t *testing.T) {
	const payload = `{"_id":"PAC:37375748","proteome":"447","primaryidentifier":"ATCG00500","start":"57074","end":"58541","strand":"1","scaffold":"ChrC","symbols":["ACCD"],"deflines":["acetyl-CoA carboxylase carboxyl transferase subunit beta"],"auto_defline":"K01963 - acetyl-CoA carboxylase carboxyl transferase subunit beta (accD)","organism":{"organism_shortname":"A.thaliana","proteome":447,"tax_id":"3702","genome_version":"TAIR9","organism_name":"Arabidopsis thaliana","organism_commonname":"thale cress","annotation_version":"Araport11"},"transcripts":[{"cds_fmax":"58541","is_primary":"1","protein":"ATCG00500.1","uniprot":["A0A1B1W4V3"],"exon":{"exons":"1,57074,58541,1,0","scaffold":"ChrC"},"proteinLength":"488","secondaryidentifier":"PAC:37375748","primaryidentifier":"ATCG00500.1","transcript_fmin":"57074","cds_fmin":"57074","annotations":[{"db":"InterPro","accession":"IPR000438"}]}],"annotation_definitions":[{"db":"Pathway","name":"fatty acid biosynthesis initiation I"}]}`
	var gene GeneRecord
	if err := json.Unmarshal([]byte(payload), &gene); err != nil {
		t.Fatalf("decode current Phytozome gene record: %v", err)
	}
	row, err := buildKeywordResultRow("ATCG00500", SearchTypePhytozomeID, model.SpeciesCandidate{ProteomeID: 447, JBrowseName: "Athaliana_Araport11"}, gene)
	if err != nil {
		t.Fatal(err)
	}
	if row.ProteinID != "ATCG00500.1" || row.TranscriptID != "ATCG00500.1" || row.SequenceID != "PAC:37375748" {
		t.Fatalf("current protein/transcript identifiers were not mapped: %#v", row)
	}
	if row.Genome != "Arabidopsis thaliana Araport11 (Phytozome genome ID: 447; NCBI taxonomy ID: 3702)" || row.SequenceHeaderLabel != "Arabidopsis thaliana Araport11" {
		t.Fatalf("current organism/release columns were not mapped: %#v", row)
	}
	if row.Location != "ChrC:57074..58541 forward" || row.Symbols != "ACCD" || row.Description != "acetyl-CoA carboxylase carboxyl transferase subunit beta" {
		t.Fatalf("current gene annotation columns were not mapped: %#v", row)
	}
}
