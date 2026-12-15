package interpro

import (
	"encoding/json"
	"testing"
)

func TestInterProNumericWireFieldsAcceptStringVariants(t *testing.T) {
	var page apiPage
	if err := json.Unmarshal([]byte(`{"metadata":{"length":"300"},"results":[{"proteins":[{"protein_length":300,"entry_protein_locations":[{"fragments":[{"start":"10","end":20,"dc-status":"T"}]}]}]}]}`), &page); err != nil {
		t.Fatal(err)
	}
	if page.Metadata.Length != 300 || page.Results[0].Proteins[0].ProteinLength != 300 {
		t.Fatalf("unexpected InterPro response: %#v", page)
	}
	if got := page.Results[0].toMatch().Regions; len(got) != 1 || got[0].Start != 10 || got[0].End != 20 {
		t.Fatalf("unexpected decoded regions: %#v", got)
	}
}
