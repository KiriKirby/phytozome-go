package workflow

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KiriKirby/phytozome-go/internal/megaphgo"
	"github.com/KiriKirby/phytozome-go/internal/model"
	"github.com/KiriKirby/phytozome-go/internal/phylo"
	"github.com/KiriKirby/phytozome-go/internal/sessionsnapshot"
)

// This opt-in probe uses the user's real snapshot without modifying it. It
// checks joins by taxon, not by alignment order or potentially duplicated names.
func TestCanvasMSASnapshotIdentityAudit(t *testing.T) {
	path := os.Getenv("PHGO_MSA_AUDIT_SNAPSHOT")
	if path == "" {
		t.Skip("set PHGO_MSA_AUDIT_SNAPSHOT for the real snapshot audit")
	}
	snapshot, err := sessionsnapshot.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Canvas == nil || snapshot.Canvas.Tree == nil {
		t.Fatal("snapshot has no Canvas tree")
	}
	w := NewBlastWizard(nil)
	w.hydrateSnapshotSequenceCache(snapshot.SequenceCache)
	items := w.hydrateCanvasRowSequenceData(canvasItemsFromSnapshot(snapshot.Canvas.Items))
	payload := snapshot.Canvas.Tree.LastPayload
	if payload.AlignedFASTA == "" {
		payload.AlignedFASTA = snapshot.Canvas.Tree.LastAlignedFASTA
	}
	records := payload.Metadata.Records
	if len(records) == 0 {
		t.Fatal("snapshot has no taxa")
	}
	aligned := auditFASTA(payload.AlignedFASTA)
	seen := map[string]bool{}
	for _, record := range records {
		if seen[record.TaxonID] {
			t.Fatalf("duplicate taxon %s", record.TaxonID)
		}
		seen[record.TaxonID] = true
		if record.CanvasItemIndex >= len(items) || record.CanvasRow >= len(items[record.CanvasItemIndex].Rows) {
			t.Fatalf("invalid coordinates: %#v", record)
		}
		seq := aligned[record.TaxonID]
		if seq == "" {
			t.Fatalf("missing alignment for %s", record.TaxonID)
		}
		row := items[record.CanvasItemIndex].Rows[record.CanvasRow]
		selected := canvasSelectedRow{ItemTitle: items[record.CanvasItemIndex].Title, ItemIndex: record.CanvasItemIndex, RowIndex: record.CanvasRow, Row: row}
		choice, err := w.canvasTreeSequenceForSettings(context.Background(), selected, phylo.DefaultTreeSettings())
		if err != nil {
			t.Fatal(err)
		}
		clean := func(s string) string {
			return strings.TrimRight(strings.Map(func(r rune) rune {
				if r == '-' || r == '.' || r == ' ' || r == '\r' || r == '\n' {
					return -1
				}
				return r
			}, strings.ToUpper(s)), "*")
		}
		if clean(seq) != clean(choice.Sequence) {
			t.Fatalf("taxon %s Canvas [%d,%d] sequence mismatch", record.TaxonID, record.CanvasItemIndex+1, record.CanvasRow+1)
		}
	}
	t.Logf("snapshot identities verified: taxa=%d FASTA=%d Canvas=%d", len(records), len(aligned), len(items))

	if os.Getenv("PHGO_MSA_AUDIT_RUNTIME") != "" {
		w.canvasTreeLastPlan = phylo.RunPlan{Records: records}
		w.updateCanvasTreeMSARowMap(w.canvasTreeLastPlan)
		original := items[0].Rows[0]
		original.RowNumber = len(items[0].Rows) + 1
		original.DisplayName = "Added row identity regression"
		original.DisplayNameLocked = true
		items[0].Rows = append(items[0].Rows, original)
		items[0].Selected = append(normalizeCanvasSelection(items[0].Selected, len(items[0].Rows)-1), true)
		state := canvasLaunchState{Items: items}
		selected := w.selectedCanvasRowsInCurrentOrder(items, false)
		bundle := filepath.Join(repoRootForWorkflowRuntimeProbeTest(t), "bin", "phytozome-go_windows_amd64_wezterm")
		oldWD, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(bundle); err != nil {
			t.Fatal(err)
		}
		defer os.Chdir(oldWD)
		exe, cleanup, err := megaphgo.PrepareExecution(filepath.Join(bundle, "mega-phgo-runtime.bin"))
		if err != nil {
			t.Fatal(err)
		}
		defer cleanup()
		result, err := w.buildCanvasTreeArtifactsWithRuntime(context.Background(), state, selected, phylo.DefaultTreeSettings(), workflowSourceExeRuntime{exe: exe})
		if err != nil {
			t.Fatalf("real runtime with appended row: %v", err)
		}
		payload = result.Plan.ToArtifactSet().Payload
		if len(payload.Metadata.Records) != len(records)+1 {
			t.Fatalf("added row lost: got %d", len(payload.Metadata.Records))
		}
		refreshed := auditFASTA(payload.AlignedFASTA)
		for _, record := range payload.Metadata.Records {
			row := items[record.CanvasItemIndex].Rows[record.CanvasRow]
			choice, err := w.canvasTreeSequenceForSettings(context.Background(), canvasSelectedRow{ItemTitle: items[record.CanvasItemIndex].Title, ItemIndex: record.CanvasItemIndex, RowIndex: record.CanvasRow, Row: row}, phylo.DefaultTreeSettings())
			if err != nil {
				t.Fatal(err)
			}
			clean := func(s string) string {
				return strings.TrimRight(strings.NewReplacer("-", "", ".", "", " ", "", "\n", "", "\r", "").Replace(strings.ToUpper(s)), "*")
			}
			if clean(refreshed[record.TaxonID]) != clean(choice.Sequence) {
				t.Fatalf("refreshed taxon %s mismatches Canvas [%d,%d]", record.TaxonID, record.CanvasItemIndex+1, record.CanvasRow+1)
			}
		}
		t.Logf("real MEGA runtime appended-row refresh verified: taxa=%d artifacts=%s", len(payload.Metadata.Records), result.ArtifactDir)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := phylo.NewViewerServer("127.0.0.1:0")
	if err := server.Start(ctx); err != nil {
		t.Fatal(err)
	}
	payload.SessionID = "audit"
	payload.Title = "MSA snapshot regression audit"
	payload.UpdatedAt = time.Now()
	server.SetMSAPayload("audit", payload)
	if snapshot.CanvasMSA != nil && os.Getenv("PHGO_MSA_AUDIT_RUNTIME") == "" {
		server.SetMSAState("audit", snapshot.CanvasMSA.State)
	}
	response, err := http.Get(server.URL() + "/sessions/audit/aligned.fasta")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	ordered := strings.Split(strings.TrimSpace(string(body)), ">")
	if len(ordered)-1 != len(payload.Metadata.Records) {
		t.Fatalf("served alignment lost rows: %d", len(ordered)-1)
	}
	for i, record := range payload.Metadata.Records {
		token := "phgo_taxon_id64:" + base64.RawURLEncoding.EncodeToString([]byte(record.TaxonID))
		if !strings.Contains(strings.SplitN(ordered[i+1], "\n", 2)[0], token) {
			t.Fatalf("served row %d taxon mismatch", i)
		}
	}
	t.Logf("MSA_AUDIT_URL=%s/sessions/audit/msa", server.URL())
	t.Logf("TREE_AUDIT_URL=%s/sessions/audit", server.URL())
	if os.Getenv("PHGO_MSA_AUDIT_SERVE") != "" {
		t.Log(fmt.Sprintf("Serving isolated audit for up to 15 minutes; source snapshot stays unchanged (%s)", model.CanvasKindFasta))
		select {
		case <-ctx.Done():
		case <-time.After(15 * time.Minute):
		}
	}
}

func auditFASTA(text string) map[string]string {
	out := map[string]string{}
	id := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, ">") {
			id = strings.Fields(strings.TrimPrefix(line, ">"))[0]
		} else if id != "" {
			out[id] += line
		}
	}
	return out
}
