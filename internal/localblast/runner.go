// Package localblast runs NCBI BLAST+ against a prepared local FASTA database.
// It is shared by database adapters so their BLAST parameters stay identical.
package localblast

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/KiriKirby/phytozome-go/internal/blastplus"
	"github.com/KiriKirby/phytozome-go/internal/model"
	"github.com/KiriKirby/phytozome-go/internal/progressctx"
)

type threadsKey struct{}

var databaseLocks sync.Map

// WithThreads supplies a per-process worker budget. A value of zero keeps the
// default of one BLAST+ thread, allowing the workflow to bound batch fan-out.
func WithThreads(ctx context.Context, threads int) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if threads < 1 {
		threads = 1
	}
	return context.WithValue(ctx, threadsKey{}, threads)
}

// CachePrefix returns a stable short BLAST database prefix for one FASTA and
// database type. The source key should include the immutable release/URL.
func CachePrefix(cacheRoot, sourceKey, dbType string) (string, error) {
	cacheRoot = strings.TrimSpace(cacheRoot)
	dbType = strings.ToLower(strings.TrimSpace(dbType))
	if cacheRoot == "" || sourceKey == "" || (dbType != "prot" && dbType != "nucl") {
		return "", fmt.Errorf("invalid local BLAST database cache identity")
	}
	digest := sha256.Sum256([]byte(dbType + "\x00" + sourceKey))
	dir := filepath.Join(cacheRoot, dbType+"_"+hex.EncodeToString(digest[:12]))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create local BLAST database cache: %w", err)
	}
	return filepath.Join(dir, "db"), nil
}

// RunXML prepares a local database if needed, executes the matching BLAST+
// program with the shared BlastRequest settings, and returns NCBI BLAST XML.
func RunXML(ctx context.Context, request model.BlastRequest, fastaPath, dbPrefix, dbType string) ([]byte, error) {
	program := normalizeProgram(request.Program)
	if program == "" {
		return nil, fmt.Errorf("unsupported local BLAST program %q", request.Program)
	}
	dbType = strings.ToLower(strings.TrimSpace(dbType))
	if dbType != databaseTypeForProgram(program) {
		return nil, fmt.Errorf("local %s requires a %s database, got %q", program, databaseTypeForProgram(program), dbType)
	}
	if err := blastplus.EnsureToolsOnPath("makeblastdb", program); err != nil {
		return nil, err
	}
	if err := ensureDatabase(ctx, fastaPath, dbPrefix, dbType); err != nil {
		return nil, err
	}
	query, err := normalizeQuery(request.Sequence)
	if err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp("", "phgo-local-blast-")
	if err != nil {
		return nil, fmt.Errorf("create local BLAST work directory: %w", err)
	}
	defer os.RemoveAll(tmpDir)
	queryPath := filepath.Join(tmpDir, "query.fasta")
	if err := os.WriteFile(queryPath, []byte(query), 0o600); err != nil {
		return nil, fmt.Errorf("write local BLAST query: %w", err)
	}
	outputPath := filepath.Join(tmpDir, "results.xml")
	args := []string{"-query", queryPath, "-db", dbPrefix, "-outfmt", "5", "-out", outputPath}
	if threads := localThreads(ctx); threads > 1 {
		args = append(args, "-num_threads", strconv.Itoa(threads))
	}
	if value := strings.TrimSpace(request.EValue); value != "" && value != "-1" {
		args = append(args, "-evalue", value)
	}
	if request.AlignmentsToShow > 0 {
		args = append(args, "-max_target_seqs", strconv.Itoa(request.AlignmentsToShow))
	}
	if value := normalizedWordSize(request.WordLength); value != "" {
		args = append(args, "-word_size", value)
	}
	if !request.AllowGaps {
		args = append(args, "-ungapped")
		if program == "blastp" || program == "blastx" || program == "tblastn" {
			args = append(args, "-comp_based_stats", "F")
		}
	}
	if program == "blastn" {
		if request.FilterQuery {
			args = append(args, "-dust", "yes")
		} else {
			args = append(args, "-dust", "no")
		}
	} else if program == "blastp" || program == "blastx" || program == "tblastn" {
		if request.FilterQuery {
			args = append(args, "-seg", "yes")
		} else {
			args = append(args, "-seg", "no")
		}
	}
	if matrix := normalizedMatrix(request.ComparisonMatrix, program); matrix != "" {
		args = append(args, "-matrix", matrix)
	}
	progressctx.Report(ctx, 80, fmt.Sprintf("Running local %s...", strings.ToUpper(program)))
	command := exec.CommandContext(ctx, program, args...)
	var stderr bytes.Buffer
	command.Stdout = io.Discard
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("local %s failed: %w%s", program, err, capturedOutput(stderr.String()))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	payload, err := os.ReadFile(outputPath)
	if err != nil {
		return nil, fmt.Errorf("read local BLAST XML: %w", err)
	}
	return payload, nil
}

func ensureDatabase(ctx context.Context, fastaPath, prefix, dbType string) error {
	fastaPath = strings.TrimSpace(fastaPath)
	prefix = strings.TrimSpace(prefix)
	if fastaPath == "" || prefix == "" {
		return fmt.Errorf("local BLAST requires a FASTA path and database prefix")
	}
	lockValue, _ := databaseLocks.LoadOrStore(prefix, &sync.Mutex{})
	lock := lockValue.(*sync.Mutex)
	lock.Lock()
	defer lock.Unlock()
	if blastDatabaseComplete(prefix, dbType) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(prefix), 0o755); err != nil {
		return err
	}
	info, err := os.Stat(fastaPath)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return fmt.Errorf("local BLAST FASTA is missing or empty: %s", fastaPath)
	}
	tmpDir, err := os.MkdirTemp(filepath.Dir(prefix), ".makeblastdb-*")
	if err != nil {
		return fmt.Errorf("create temporary BLAST database directory: %w", err)
	}
	defer os.RemoveAll(tmpDir)
	tmpPrefix := filepath.Join(tmpDir, "db")
	args := []string{"-in", fastaPath, "-dbtype", dbType, "-parse_seqids", "-blastdb_version", "4", "-out", tmpPrefix}
	if err := runMakeblastdb(ctx, args); err != nil {
		_ = removeDatabaseFiles(tmpPrefix)
		args = []string{"-in", fastaPath, "-dbtype", dbType, "-blastdb_version", "4", "-out", tmpPrefix}
		if retryErr := runMakeblastdb(ctx, args); retryErr != nil {
			return fmt.Errorf("makeblastdb failed with and without -parse_seqids: %v; %w", err, retryErr)
		}
	}
	if !blastDatabaseComplete(tmpPrefix, dbType) {
		return fmt.Errorf("makeblastdb finished without a complete %s database", dbType)
	}
	files, _ := filepath.Glob(tmpPrefix + ".*")
	for _, file := range files {
		extension := strings.ToLower(filepath.Ext(file))
		if !databaseExtension(dbType, extension) {
			continue
		}
		target := prefix + extension
		if runtime.GOOS == "windows" {
			_ = os.Remove(target)
		}
		if err := os.Rename(file, target); err != nil {
			return fmt.Errorf("install local BLAST database file: %w", err)
		}
	}
	if !blastDatabaseComplete(prefix, dbType) {
		return fmt.Errorf("local %s database is incomplete after installation", dbType)
	}
	return nil
}

func runMakeblastdb(ctx context.Context, args []string) error {
	command := exec.CommandContext(ctx, "makeblastdb", args...)
	var stderr bytes.Buffer
	command.Stdout = io.Discard
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("makeblastdb: %w%s", err, capturedOutput(stderr.String()))
	}
	return nil
}

func blastDatabaseComplete(prefix, dbType string) bool {
	switch dbType {
	case "prot":
		return fileExists(prefix+".pin") && fileExists(prefix+".phr") && fileExists(prefix+".psq")
	case "nucl":
		return fileExists(prefix+".nin") && fileExists(prefix+".nhr") && fileExists(prefix+".nsq")
	default:
		return false
	}
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}

func removeDatabaseFiles(prefix string) error {
	files, _ := filepath.Glob(prefix + ".*")
	for _, file := range files {
		if databaseExtension("prot", strings.ToLower(filepath.Ext(file))) || databaseExtension("nucl", strings.ToLower(filepath.Ext(file))) {
			if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}

func databaseExtension(dbType, extension string) bool {
	switch dbType {
	case "prot":
		return extension == ".pin" || extension == ".phr" || extension == ".psq" || extension == ".pot" || extension == ".ptf" || extension == ".pto" || extension == ".pog" || extension == ".psd" || extension == ".psi"
	case "nucl":
		return extension == ".nin" || extension == ".nhr" || extension == ".nsq" || extension == ".not" || extension == ".ntf" || extension == ".nto" || extension == ".nog" || extension == ".nsd" || extension == ".nsi"
	default:
		return false
	}
}

func normalizeProgram(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimPrefix(value, "local:")
	switch value {
	case "blastp", "blastn", "blastx", "tblastn":
		return value
	default:
		return ""
	}
}

func databaseTypeForProgram(program string) string {
	switch program {
	case "blastp", "blastx":
		return "prot"
	case "blastn", "tblastn":
		return "nucl"
	default:
		return ""
	}
}

func normalizeQuery(sequence string) (string, error) {
	sequence = strings.TrimSpace(sequence)
	if sequence == "" {
		return "", fmt.Errorf("empty local BLAST query")
	}
	if strings.HasPrefix(sequence, ">") {
		return sequence + "\n", nil
	}
	sequence = strings.Join(strings.Fields(sequence), "")
	if sequence == "" {
		return "", fmt.Errorf("empty local BLAST query")
	}
	return ">query\n" + sequence + "\n", nil
}

func normalizedWordSize(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "default") {
		return ""
	}
	if _, err := strconv.Atoi(value); err != nil {
		return ""
	}
	return value
}

func normalizedMatrix(value, program string) string {
	if program != "blastp" && program != "blastx" && program != "tblastn" {
		return ""
	}
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "default") {
		return ""
	}
	return value
}

func capturedOutput(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	lines := strings.Split(value, "\n")
	if len(lines) > 8 {
		lines = append(lines[:8], "...")
	}
	return "\n" + strings.Join(lines, "\n")
}

func localThreads(ctx context.Context) int {
	if ctx != nil {
		if value, ok := ctx.Value(threadsKey{}).(int); ok && value > 0 {
			return value
		}
	}
	return 1
}
