// The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0);
// you may not use this file except in compliance with the License. You may obtain a copy of the License at
// https://opensource.org/license/CPAL-1.0. Software distributed under the License is distributed on an "AS IS"
// basis, WITHOUT WARRANTY OF ANY KIND, either express or implied. The Original Code is phytozome GO. The
// Initial Developer is wangsychn. All portions of the code written by wangsychn are Copyright (c) 2026
// wangsychn. All Rights Reserved. Contributor(s): .

package externalapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"

	"github.com/KiriKirby/phytozome-go/internal/model"
	"github.com/KiriKirby/phytozome-go/internal/workflow"
)

const SchemaVersion = "phgo.external/v1"

type Request struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type Notification struct {
	JSONRPC string                   `json:"jsonrpc"`
	Method  string                   `json:"method"`
	Params  workflow.AutomationEvent `json:"params"`
}

type MethodDescription struct {
	Name       string `json:"name"`
	Summary    string `json:"summary"`
	ParamsType string `json:"params_type"`
	ResultType string `json:"result_type"`
}

type Description struct {
	SchemaVersion    string                      `json:"schema_version"`
	Protocol         string                      `json:"protocol"`
	Transport        []string                    `json:"transport"`
	Methods          []MethodDescription         `json:"methods"`
	FASTAHeaderModes []model.FastaHeaderMode     `json:"fasta_header_modes"`
	FamilyRanking    []model.FamilyRankingColumn `json:"family_ranking_columns"`
	Surface          workflow.AutomationSurface  `json:"surface"`
}

type Server struct {
	out    io.Writer
	mu     sync.Mutex
	engine *workflow.AutomationEngine
}

func New(out io.Writer, log io.Writer) *Server {
	server := &Server{out: out}
	server.engine = workflow.NewAutomationEngine(log, func(event workflow.AutomationEvent) {
		server.write(Notification{JSONRPC: "2.0", Method: "event", Params: event})
	})
	return server
}

func Describe() Description {
	return Description{
		SchemaVersion: SchemaVersion,
		Protocol:      "JSON-RPC 2.0 compatible request/response with PHgo event notifications",
		Transport:     []string{"newline-delimited JSON over stdin/stdout", "one-shot JSON file or stdin call"},
		Methods: []MethodDescription{
			{Name: "system.describe", Summary: "Enumerate methods, schemas, enum values, and ranking columns.", ParamsType: "object", ResultType: "Description"},
			{Name: "species.list", Summary: "List or search the live species catalog for a data source.", ParamsType: "AutomationSpeciesListRequest", ResultType: "AutomationSpeciesListResult"},
			{Name: "keyword.search", Summary: "Run normal/wide/broad keyword search without opening the TUI.", ParamsType: "AutomationKeywordSearchRequest", ResultType: "AutomationKeywordSearchResult"},
			{Name: "keyword.run", Summary: "Search, select, and export keyword XLSX/FASTA/session files without opening the TUI.", ParamsType: "AutomationKeywordRunRequest", ResultType: "AutomationKeywordRunResult"},
			{Name: "sequence.resolve", Summary: "Resolve FASTA, report URLs, and source identifiers into a query sequence.", ParamsType: "AutomationSequenceResolveRequest", ResultType: "AutomationSequenceResolveResult"},
			{Name: "runtime.status", Summary: "Inspect BLAST+, CYP, and symbol-name database availability.", ParamsType: "AutomationRuntimeStatusRequest", ResultType: "AutomationRuntimeStatusResult"},
			{Name: "runtime.install", Summary: "Explicitly install or update a managed runtime component.", ParamsType: "AutomationRuntimeInstallRequest", ResultType: "AutomationRuntimeComponent"},
			{Name: "session.inspect", Summary: "Read safe metadata and row counts from a .pgo session without automating canvas/tree/MSA.", ParamsType: "AutomationSessionInspectRequest", ResultType: "AutomationSessionInspectResult"},
			{Name: "workflow.run", Summary: "Resolve queries, run parallel BLAST targets, apply motifs/family merging, and export XLSX/FASTA.", ParamsType: "AutomationBatchRequest", ResultType: "AutomationBatchResult"},
		},
		FASTAHeaderModes: []model.FastaHeaderMode{model.FastaHeaderModePhgo, model.FastaHeaderModePhgoLite, model.FastaHeaderModeOriginal, model.FastaHeaderModeMinimal, model.FastaHeaderModeDisplayName},
		FamilyRanking:    model.FamilyRankingColumns(),
		Surface:          workflow.AutomationSurfaceDescription(),
	}
}

func (s *Server) Serve(ctx context.Context, in io.Reader) error {
	scanner := bufio.NewScanner(in)
	buffer := make([]byte, 64*1024)
	scanner.Buffer(buffer, 64*1024*1024)
	for scanner.Scan() {
		var request Request
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			s.write(Response{JSONRPC: "2.0", Error: &Error{Code: -32700, Message: "parse error", Data: err.Error()}})
			continue
		}
		response := s.Handle(ctx, request)
		if len(request.ID) > 0 {
			s.write(response)
		}
	}
	return scanner.Err()
}

func (s *Server) Handle(ctx context.Context, request Request) Response {
	response := Response{JSONRPC: "2.0", ID: request.ID}
	result, err := s.call(ctx, request.Method, request.Params)
	if err != nil {
		response.Error = &Error{Code: -32000, Message: err.Error()}
		return response
	}
	response.Result = result
	return response
}

func (s *Server) call(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case "system.describe":
		return Describe(), nil
	case "species.list":
		var request workflow.AutomationSpeciesListRequest
		if err := decodeParams(params, &request); err != nil {
			return nil, err
		}
		return s.engine.ListSpecies(ctx, request)
	case "keyword.search":
		var request workflow.AutomationKeywordSearchRequest
		if err := decodeParams(params, &request); err != nil {
			return nil, err
		}
		return s.engine.SearchKeywords(ctx, request)
	case "keyword.run":
		var request workflow.AutomationKeywordRunRequest
		if err := decodeParams(params, &request); err != nil {
			return nil, err
		}
		return s.engine.RunKeyword(ctx, request)
	case "sequence.resolve":
		var request workflow.AutomationSequenceResolveRequest
		if err := decodeParams(params, &request); err != nil {
			return nil, err
		}
		return s.engine.ResolveSequence(ctx, request)
	case "runtime.status":
		var request workflow.AutomationRuntimeStatusRequest
		if err := decodeParams(params, &request); err != nil {
			return nil, err
		}
		return s.engine.RuntimeStatus(ctx, request), nil
	case "runtime.install":
		var request workflow.AutomationRuntimeInstallRequest
		if err := decodeParams(params, &request); err != nil {
			return nil, err
		}
		return s.engine.InstallRuntime(ctx, request)
	case "session.inspect":
		var request workflow.AutomationSessionInspectRequest
		if err := decodeParams(params, &request); err != nil {
			return nil, err
		}
		return s.engine.InspectSession(request)
	case "workflow.run":
		var request workflow.AutomationBatchRequest
		if err := decodeParams(params, &request); err != nil {
			return nil, err
		}
		return s.engine.RunBatch(ctx, request)
	default:
		return nil, fmt.Errorf("method not found: %s", method)
	}
}

func decodeParams(raw json.RawMessage, target any) error {
	if len(raw) == 0 || string(raw) == "null" {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("invalid params: %w", err)
	}
	return nil
}

func (s *Server) write(value any) {
	if s.out == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	encoder := json.NewEncoder(s.out)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
}
