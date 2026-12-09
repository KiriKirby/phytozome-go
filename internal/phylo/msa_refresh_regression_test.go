package phylo

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestMSARefreshClearsEditsAndRejectsOldPageSave(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := NewViewerServer("127.0.0.1:0")
	if err := server.Start(ctx); err != nil {
		t.Fatal(err)
	}
	endpoint := server.URL() + "/sessions/refresh"
	old := `{"updated_at":"2026-12-09T12:00:00Z","aligned_fasta":">a\nAAAA\n","metadata":{"records":[{"taxon_id":"a","display_name":"first"}]}}`
	putViewerPayload(t, endpoint+"/payload", []byte(old))
	server.SetMSAState("refresh", MSAState{Sequences: []MSASequenceState{{TaxonID: "a", Sequence: "WRONG"}}, Features: []map[string]any{{"type": "old"}}, Colours: map[string]any{"text": "#123456"}})
	fresh := `{"updated_at":"2026-12-10T12:00:00Z","aligned_fasta":">b\nBBBB\n>a\nAAAA\n","metadata":{"records":[{"taxon_id":"a","display_name":"first"},{"taxon_id":"b","display_name":"added"}]}}`
	putViewerPayload(t, endpoint+"/payload?reset_msa=true", []byte(fresh))
	state := server.GetMSAState("refresh")
	if len(state.Sequences)+len(state.Features)+len(state.Colours) != 0 {
		t.Fatalf("refresh retained durable state: %#v", state)
	}
	stale := `{"payload_updated_at":"2026-12-09T12:00:00Z","sequences":[{"taxon_id":"a","sequence":"WRONG"}]}`
	req, _ := http.NewRequest(http.MethodPut, endpoint+"/msa/state", strings.NewReader(stale))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale save: %s", resp.Status)
	}
	req, _ = http.NewRequest(http.MethodPost, endpoint+"/msa/apply", strings.NewReader(stale))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale apply: %s", resp.Status)
	}
	resp, err = http.Get(endpoint + "/aligned.fasta")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(body), "WRONG") || strings.Index(string(body), "AAAA") > strings.Index(string(body), "BBBB") {
		t.Fatalf("incorrect sequence identity/order: %s", body)
	}
}

func TestMSAManualResetClearsCompleteState(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := NewViewerServer("127.0.0.1:0")
	if err := server.Start(ctx); err != nil {
		t.Fatal(err)
	}
	server.SetMSAPayload("reset", ViewerPayload{UpdatedAt: time.Now(), Metadata: Metadata{Records: []InputRecord{{TaxonID: "a"}}}})
	server.SetMSAState("reset", MSAState{Features: []map[string]any{{"type": "saved"}}, Settings: map[string]any{"show_boxes": false}})
	req, _ := http.NewRequest(http.MethodPut, server.URL()+"/sessions/reset/msa/state?reset=true", strings.NewReader(`{}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	state := server.GetMSAState("reset")
	if len(state.Features) > 0 || len(state.Settings) > 0 || len(state.Rows) != 1 {
		t.Fatalf("reset incomplete: %#v", state)
	}
}

func TestMSAAlignmentTaxonJoinRejectsMissingDuplicateAndUnknown(t *testing.T) {
	payload := ViewerPayload{Metadata: Metadata{Records: []InputRecord{{TaxonID: "a"}, {TaxonID: "b"}}}}
	for _, fasta := range []string{">a\nAAAA\n", ">a\nAAAA\n>a\nBBBB\n", ">a\nAAAA\n>b\nBBBB\n>c\nCCCC\n"} {
		payload.AlignedFASTA = fasta
		if _, err := orderMSAAlignedFASTA(payload); err == nil {
			t.Fatalf("accepted ambiguous alignment: %s", fasta)
		}
	}
	payload.AlignedFASTA = ">b\nBB\nBB\n>a\nAAAA\n"
	ordered, err := orderMSAAlignedFASTA(payload)
	if err != nil || ordered != ">a\nAAAA\n>b\nBBBB\n" {
		t.Fatalf("join: %q %v", ordered, err)
	}
}

func TestMSAExplicitEmptySurvivesSnapshotJSONAndMerge(t *testing.T) {
	before := MSAState{Features: []map[string]any{}, Groups: []map[string]any{}, Colours: map[string]any{}, Sequences: []MSASequenceState{}}
	data, err := json.Marshal(before)
	if err != nil {
		t.Fatal(err)
	}
	var after MSAState
	if err = json.Unmarshal(data, &after); err != nil {
		t.Fatal(err)
	}
	merged := mergeMSAState(MSAState{Features: []map[string]any{{"type": "deleted"}}, Colours: map[string]any{"old": true}}, after)
	if merged.Features == nil || merged.Colours == nil || len(merged.Features) != 0 || len(merged.Colours) != 0 || after.Sequences == nil || after.Groups == nil {
		t.Fatalf("explicit clears resurrected: %s %#v", data, merged)
	}
}
