// Package jsoncompat contains narrow JSON adapters for third-party APIs whose
// scalar representation is unstable. Keep these types at the wire boundary;
// application models and PHgo-owned files should continue to use strict types.
package jsoncompat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// String accepts a JSON string or number and preserves its textual value.
// It deliberately rejects booleans, arrays, and objects so an unrelated API
// shape change cannot silently become an identifier.
type String string

func (s *String) UnmarshalJSON(data []byte) error {
	if s == nil {
		return fmt.Errorf("jsoncompat.String: UnmarshalJSON on nil pointer")
	}
	data = bytes.TrimSpace(data)
	if bytes.Equal(data, []byte("null")) {
		*s = ""
		return nil
	}
	if len(data) > 0 && data[0] == '"' {
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		*s = String(value)
		return nil
	}
	if !validJSONNumber(data) {
		return fmt.Errorf("expected JSON string or number, got %s", scalarKind(data))
	}
	*s = String(data)
	return nil
}

// Strings accepts an array whose elements are JSON strings, numbers, or null.
// The array shape itself remains strict.
type Strings []string

func (s *Strings) UnmarshalJSON(data []byte) error {
	if s == nil {
		return fmt.Errorf("jsoncompat.Strings: UnmarshalJSON on nil pointer")
	}
	data = bytes.TrimSpace(data)
	if bytes.Equal(data, []byte("null")) {
		*s = nil
		return nil
	}
	var values []json.RawMessage
	if err := json.Unmarshal(data, &values); err != nil {
		return fmt.Errorf("expected JSON array of strings or numbers: %w", err)
	}
	out := make([]string, len(values))
	for index, raw := range values {
		var value String
		if err := json.Unmarshal(raw, &value); err != nil {
			return fmt.Errorf("element %d: %w", index, err)
		}
		out[index] = string(value)
	}
	*s = out
	return nil
}

// Int accepts an integral base-10 JSON number or a string containing one.
type Int int

func (i *Int) UnmarshalJSON(data []byte) error {
	if i == nil {
		return fmt.Errorf("jsoncompat.Int: UnmarshalJSON on nil pointer")
	}
	data = bytes.TrimSpace(data)
	if bytes.Equal(data, []byte("null")) {
		*i = 0
		return nil
	}
	value := string(data)
	if len(data) > 0 && data[0] == '"' {
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		value = strings.TrimSpace(value)
	}
	if value == "" {
		*i = 0
		return nil
	}
	number, err := strconv.ParseInt(value, 10, 0)
	if err != nil {
		return fmt.Errorf("expected integral JSON number or numeric string, got %q: %w", value, err)
	}
	*i = Int(number)
	return nil
}

func validJSONNumber(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return false
	}
	if _, ok := value.(json.Number); !ok {
		return false
	}
	var extra any
	return decoder.Decode(&extra) == io.EOF
}

func scalarKind(data []byte) string {
	if len(data) == 0 {
		return "empty input"
	}
	switch data[0] {
	case '{':
		return "object"
	case '[':
		return "array"
	default:
		return strconv.Quote(string(data))
	}
}
