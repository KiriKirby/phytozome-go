package externalapi

import (
	"context"
	"encoding/json"
	"testing"
)

func TestDescribeListsStableCoreMethods(t *testing.T) {
	description := Describe()
	if description.SchemaVersion != SchemaVersion {
		t.Fatalf("schema version = %q", description.SchemaVersion)
	}
	want := map[string]bool{
		"system.describe": false, "species.list": false, "keyword.search": false,
		"keyword.run": false, "sequence.resolve": false, "runtime.status": false,
		"runtime.install": false, "session.inspect": false, "workflow.run": false,
	}
	for _, method := range description.Methods {
		if _, ok := want[method.Name]; ok {
			want[method.Name] = true
		}
	}
	for method, found := range want {
		if !found {
			t.Errorf("method %s was not described", method)
		}
	}
	if len(description.Surface.ExcludedSurfaces) != 3 {
		t.Fatalf("excluded surfaces = %v", description.Surface.ExcludedSurfaces)
	}
	if len(description.Surface.NCBISearchTypes) == 0 {
		t.Fatal("NCBI search types were not described")
	}
}

func TestHandleDiscoversSurfaceAndSupportsRuntimeStatus(t *testing.T) {
	server := New(nil, nil)
	response := server.Handle(context.Background(), Request{Method: "system.describe"})
	if response.Error != nil {
		t.Fatal(response.Error)
	}
	encoded, err := json.Marshal(response.Result)
	if err != nil {
		t.Fatal(err)
	}
	var description map[string]any
	if err := json.Unmarshal(encoded, &description); err != nil {
		t.Fatal(err)
	}
	if description["surface"] == nil {
		t.Fatal("system.describe omitted surface inventory")
	}
	status := server.Handle(context.Background(), Request{Method: "runtime.status", Params: json.RawMessage(`{"components":["symbolname"]}`)})
	if status.Error != nil {
		t.Fatal(status.Error)
	}
}

func TestHandleRejectsUnknownMethod(t *testing.T) {
	response := New(nil, nil).Handle(context.Background(), Request{Method: "canvas.edit"})
	if response.Error == nil || response.Error.Message == "" {
		t.Fatal("unknown method should return a protocol error")
	}
}

func TestHandleResolvesFASTAWithoutSourceSelection(t *testing.T) {
	params := json.RawMessage(`{"input":">api-test\nMSTES"}`)
	response := New(nil, nil).Handle(context.Background(), Request{Method: "sequence.resolve", Params: params})
	if response.Error != nil {
		t.Fatal(response.Error)
	}
	encoded, err := json.Marshal(response.Result)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Resolved bool `json:"resolved"`
		Source   struct {
			SequenceKind    string `json:"SequenceKind"`
			ProteinSequence string `json:"ProteinSequence"`
		} `json:"source"`
	}
	if err := json.Unmarshal(encoded, &result); err != nil {
		t.Fatal(err)
	}
	if !result.Resolved || result.Source.SequenceKind != "protein" || result.Source.ProteinSequence != "MSTES" {
		t.Fatalf("unexpected sequence resolution: %s", encoded)
	}
}
