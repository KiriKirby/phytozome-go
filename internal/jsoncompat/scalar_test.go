package jsoncompat

import (
	"encoding/json"
	"testing"
)

func TestStringAcceptsStringNumberAndNull(t *testing.T) {
	tests := []struct {
		input string
		want  String
	}{
		{`"12345"`, "12345"},
		{`12345`, "12345"},
		{`-2.5e+3`, "-2.5e+3"},
		{`null`, ""},
	}
	for _, test := range tests {
		var got String
		if err := json.Unmarshal([]byte(test.input), &got); err != nil {
			t.Fatalf("Unmarshal(%s): %v", test.input, err)
		}
		if got != test.want {
			t.Fatalf("Unmarshal(%s) = %q, want %q", test.input, got, test.want)
		}
	}
}

func TestStringRejectsNonIdentifierShapes(t *testing.T) {
	for _, input := range []string{`true`, `{}`, `[]`} {
		var got String
		if err := json.Unmarshal([]byte(input), &got); err == nil {
			t.Fatalf("Unmarshal(%s) unexpectedly succeeded", input)
		}
	}
}

func TestIntAcceptsNumberNumericStringAndNull(t *testing.T) {
	tests := []struct {
		input string
		want  Int
	}{
		{`201`, 201},
		{`"201"`, 201},
		{`" 201 "`, 201},
		{`null`, 0},
		{`""`, 0},
	}
	for _, test := range tests {
		var got Int
		if err := json.Unmarshal([]byte(test.input), &got); err != nil {
			t.Fatalf("Unmarshal(%s): %v", test.input, err)
		}
		if got != test.want {
			t.Fatalf("Unmarshal(%s) = %d, want %d", test.input, got, test.want)
		}
	}
}

func TestIntRejectsLossyAndUnrelatedValues(t *testing.T) {
	for _, input := range []string{`1.5`, `"1.5"`, `true`, `{}`, `[]`, `"abc"`} {
		var got Int
		if err := json.Unmarshal([]byte(input), &got); err == nil {
			t.Fatalf("Unmarshal(%s) unexpectedly succeeded", input)
		}
	}
}

func TestStringsAcceptsMixedStringAndNumberArray(t *testing.T) {
	var got Strings
	if err := json.Unmarshal([]byte(`["123",456,null]`), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0] != "123" || got[1] != "456" || got[2] != "" {
		t.Fatalf("unexpected values: %#v", got)
	}
}

func TestStringsRejectsScalarAndInvalidElement(t *testing.T) {
	for _, input := range []string{`"123"`, `[true]`, `[{}]`} {
		var got Strings
		if err := json.Unmarshal([]byte(input), &got); err == nil {
			t.Fatalf("Unmarshal(%s) unexpectedly succeeded", input)
		}
	}
}
