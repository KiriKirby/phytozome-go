package localblast

import (
	"path/filepath"
	"testing"
)

func TestProgramDatabaseTypeMapping(t *testing.T) {
	for _, test := range []struct{ program, want string }{
		{"BLASTP", "prot"}, {"blastx", "prot"}, {"local:tblastn", "nucl"}, {"blastn", "nucl"},
	} {
		program := normalizeProgram(test.program)
		if got := databaseTypeForProgram(program); got != test.want {
			t.Errorf("%s maps to %q; want %q", test.program, got, test.want)
		}
	}
	for _, program := range []string{"", "megablast", "blastn-short"} {
		if got := normalizeProgram(program); got != "" {
			t.Errorf("unsupported program %q normalized to %q", program, got)
		}
	}
}

func TestCachePrefixIsStableAndSeparatesSourceAndType(t *testing.T) {
	root := t.TempDir()
	first, err := CachePrefix(root, "https://example.test/release/proteins.fa.gz", "prot")
	if err != nil {
		t.Fatal(err)
	}
	second, err := CachePrefix(root, "https://example.test/release/proteins.fa.gz", "prot")
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("unstable prefix: %q != %q", first, second)
	}
	otherSource, _ := CachePrefix(root, "https://example.test/release2/proteins.fa.gz", "prot")
	otherType, _ := CachePrefix(root, "https://example.test/release/proteins.fa.gz", "nucl")
	if first == otherSource || first == otherType || filepath.Dir(first) == filepath.Dir(otherType) {
		t.Fatal("different FASTA sources and database types must have isolated cache prefixes")
	}
}
