// The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0);
// you may not use this file except in compliance with the License. You may obtain a copy of the License at
// https://opensource.org/license/CPAL-1.0. Software distributed under the License is distributed on an "AS IS"
// basis, WITHOUT WARRANTY OF ANY KIND, either express or implied. The Original Code is phytozome GO. The
// Initial Developer is wangsychn. All portions of the code written by wangsychn are Copyright (c) 2026
// wangsychn. All Rights Reserved. Contributor(s): .

package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/KiriKirby/phytozome-go/internal/externalapi"
)

func runAPI(args []string) error {
	if len(args) == 0 {
		printAPIUsage()
		return nil
	}
	switch args[0] {
	case "serve":
		server := externalapi.New(os.Stdout, os.Stderr)
		return server.Serve(context.Background(), os.Stdin)
	case "describe", "schema":
		return writeJSON(os.Stdout, externalapi.Describe())
	case "call":
		return runAPICall(args[1:])
	case "help", "--help", "-h":
		printAPIUsage()
		return nil
	default:
		return fmt.Errorf("unknown api subcommand: %s", args[0])
	}
}

func runAPICall(args []string) error {
	fs := flag.NewFlagSet("api call", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	requestPath := fs.String("request", "-", "JSON params file path, or - for stdin")
	pretty := fs.Bool("pretty", false, "pretty-print the JSON response")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("api call requires exactly one method")
	}
	raw, err := readAPIInput(*requestPath)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		raw = []byte("{}")
	}
	server := externalapi.New(io.Discard, os.Stderr)
	response := server.Handle(context.Background(), externalapi.Request{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: fs.Arg(0), Params: raw})
	if response.Error != nil {
		return fmt.Errorf("%s", response.Error.Message)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetEscapeHTML(false)
	if *pretty {
		encoder.SetIndent("", "  ")
	}
	return encoder.Encode(response.Result)
}

func readAPIInput(path string) ([]byte, error) {
	if strings.TrimSpace(path) == "" || path == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(path)
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func printAPIUsage() {
	fmt.Println("Usage:")
	fmt.Println("  phytozome-go api describe")
	fmt.Println("  phytozome-go api serve")
	fmt.Println("  phytozome-go api call [--request FILE|-] [--pretty] METHOD")
}
