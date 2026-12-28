package iqtree

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/KiriKirby/phytozome-go/internal/appfs"
)

const (
	RepositoryURL    = "https://github.com/iqtree/iqtree3"
	LatestReleaseAPI = "https://api.github.com/repos/iqtree/iqtree3/releases/latest"
	ManifestFile     = "install.json"
)

type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

type Release struct {
	Tag         string    `json:"tag_name"`
	Name        string    `json:"name"`
	PublishedAt time.Time `json:"published_at"`
	HTMLURL     string    `json:"html_url"`
	Assets      []Asset   `json:"assets"`
}

type Manifest struct {
	SchemaVersion int       `json:"schema_version"`
	Version       string    `json:"version"`
	ReleaseURL    string    `json:"release_url"`
	AssetName     string    `json:"asset_name"`
	AssetURL      string    `json:"asset_url"`
	SHA256        string    `json:"sha256"`
	InstalledAt   time.Time `json:"installed_at"`
	Platform      string    `json:"platform"`
	Executable    string    `json:"executable"`
}

type Status struct {
	Installed        bool
	InstalledVersion string
	Executable       string
	Latest           Release
	Asset            Asset
	UpdateAvailable  bool
}

var httpClient = &http.Client{Timeout: 45 * time.Second}

func ToolsDir() (string, error) {
	root, err := appfs.ApplicationDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "iqtree3"), nil
}

func executableName() string {
	if runtime.GOOS == "windows" {
		return "iqtree3.exe"
	}
	return "iqtree3"
}

func ManagedExecutable() (string, bool, error) {
	dir, err := ToolsDir()
	if err != nil {
		return "", false, err
	}
	path := filepath.Join(dir, executableName())
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if info.IsDir() {
		return "", false, nil
	}
	return path, true, nil
}

func InstalledManifest() (Manifest, error) {
	dir, err := ToolsDir()
	if err != nil {
		return Manifest{}, err
	}
	data, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func CheckLatest(ctx context.Context) (Status, error) {
	status := Status{}
	if exe, found, err := ManagedExecutable(); err != nil {
		return status, err
	} else if found {
		status.Installed = true
		status.Executable = exe
		if manifest, err := InstalledManifest(); err == nil {
			status.InstalledVersion = strings.TrimPrefix(strings.TrimSpace(manifest.Version), "v")
		} else if version, err := ProbeVersion(ctx, exe); err == nil {
			status.InstalledVersion = version
		}
	}
	release, err := FetchLatest(ctx)
	if err != nil {
		return status, err
	}
	asset, err := SelectAsset(release, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return status, err
	}
	status.Latest = release
	status.Asset = asset
	latestVersion := strings.TrimPrefix(strings.TrimSpace(release.Tag), "v")
	status.UpdateAvailable = status.Installed && compareVersions(status.InstalledVersion, latestVersion) < 0
	return status, nil
}

func FetchLatest(ctx context.Context) (Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, LatestReleaseAPI, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "phytozome-go-iqtree3")
	resp, err := httpClient.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("IQ-TREE release check failed: HTTP %s", resp.Status)
	}
	var release Release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&release); err != nil {
		return Release{}, err
	}
	if strings.TrimSpace(release.Tag) == "" {
		return Release{}, fmt.Errorf("IQ-TREE latest release has no version tag")
	}
	return release, nil
}

func SelectAsset(release Release, goos string, goarch string) (Asset, error) {
	wanted := ""
	switch goos + "/" + goarch {
	case "windows/amd64":
		wanted = "Windows.zip"
	case "linux/amd64":
		wanted = "Linux-intel.tar.gz"
	case "linux/arm64":
		wanted = "Linux-arm.tar.gz"
	case "darwin/amd64":
		wanted = "macOS-intel.zip"
	case "darwin/arm64":
		wanted = "macOS-arm.zip"
	default:
		return Asset{}, fmt.Errorf("IQ-TREE 3 has no managed PHgo release asset for %s/%s", goos, goarch)
	}
	for _, asset := range release.Assets {
		if strings.HasSuffix(asset.Name, wanted) {
			return asset, nil
		}
	}
	return Asset{}, fmt.Errorf("IQ-TREE release %s does not contain %s", release.Tag, wanted)
}

func Install(ctx context.Context, release Release, asset Asset, progress func(message string)) (Manifest, error) {
	if strings.TrimSpace(asset.URL) == "" || strings.TrimSpace(asset.Name) == "" {
		return Manifest{}, fmt.Errorf("IQ-TREE release asset is incomplete")
	}
	target, err := ToolsDir()
	if err != nil {
		return Manifest{}, err
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return Manifest{}, err
	}
	tempRoot, err := os.MkdirTemp(parent, ".iqtree3-install-")
	if err != nil {
		return Manifest{}, err
	}
	defer os.RemoveAll(tempRoot)
	archivePath := filepath.Join(tempRoot, filepath.Base(asset.Name))
	if progress != nil {
		progress("Downloading " + asset.Name + "...")
	}
	sha, err := download(ctx, asset.URL, archivePath)
	if err != nil {
		return Manifest{}, err
	}
	extractRoot := filepath.Join(tempRoot, "extract")
	if err := os.MkdirAll(extractRoot, 0o755); err != nil {
		return Manifest{}, err
	}
	if progress != nil {
		progress("Extracting the official IQ-TREE 3 release...")
	}
	if err := extractArchive(ctx, archivePath, extractRoot); err != nil {
		return Manifest{}, err
	}
	executable, err := findExecutable(extractRoot)
	if err != nil {
		return Manifest{}, err
	}
	stage := filepath.Join(tempRoot, "stage")
	if err := copyDirectory(filepath.Dir(executable), stage); err != nil {
		return Manifest{}, err
	}
	manifest := Manifest{
		SchemaVersion: 1,
		Version:       strings.TrimPrefix(strings.TrimSpace(release.Tag), "v"),
		ReleaseURL:    release.HTMLURL,
		AssetName:     asset.Name,
		AssetURL:      asset.URL,
		SHA256:        sha,
		InstalledAt:   time.Now().UTC(),
		Platform:      runtime.GOOS + "/" + runtime.GOARCH,
		Executable:    executableName(),
	}
	manifestData, _ := json.MarshalIndent(manifest, "", "  ")
	if err := os.WriteFile(filepath.Join(stage, ManifestFile), append(manifestData, '\n'), 0o644); err != nil {
		return Manifest{}, err
	}
	if version, err := ProbeVersion(ctx, filepath.Join(stage, executableName())); err != nil {
		return Manifest{}, fmt.Errorf("verify IQ-TREE 3 release: %w", err)
	} else if compareVersions(version, manifest.Version) != 0 {
		return Manifest{}, fmt.Errorf("IQ-TREE executable version %s does not match release %s", version, manifest.Version)
	}
	backup := target + ".previous"
	_ = os.RemoveAll(backup)
	if _, err := os.Stat(target); err == nil {
		if err := os.Rename(target, backup); err != nil {
			return Manifest{}, err
		}
	}
	if err := os.Rename(stage, target); err != nil {
		if _, backupErr := os.Stat(backup); backupErr == nil {
			_ = os.Rename(backup, target)
		}
		return Manifest{}, err
	}
	_ = os.RemoveAll(backup)
	if progress != nil {
		progress("IQ-TREE " + manifest.Version + " is ready.")
	}
	return manifest, nil
}

func ProbeVersion(ctx context.Context, executable string) (string, error) {
	cmd := exec.CommandContext(ctx, executable, "--version")
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
	}
	fields := strings.Fields(string(output))
	for i, field := range fields {
		if strings.EqualFold(field, "version") && i+1 < len(fields) {
			return strings.TrimPrefix(strings.TrimSpace(fields[i+1]), "v"), nil
		}
	}
	return "", fmt.Errorf("unrecognized IQ-TREE version output")
}

func download(ctx context.Context, url string, target string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "phytozome-go-iqtree3")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download IQ-TREE release: HTTP %s", resp.Status)
	}
	file, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(file, hash), resp.Body)
	closeErr := file.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func extractArchive(ctx context.Context, archivePath string, target string) error {
	if strings.HasSuffix(strings.ToLower(archivePath), ".zip") {
		return extractZip(ctx, archivePath, target)
	}
	if strings.HasSuffix(strings.ToLower(archivePath), ".tar.gz") {
		return extractTarGz(ctx, archivePath, target)
	}
	return fmt.Errorf("unsupported IQ-TREE archive %s", filepath.Base(archivePath))
}

func extractZip(ctx context.Context, archivePath string, target string) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer reader.Close()
	for _, entry := range reader.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		path, err := safeArchivePath(target, entry.Name)
		if err != nil {
			return err
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		source, err := entry.Open()
		if err != nil {
			return err
		}
		mode := entry.Mode().Perm()
		if mode == 0 {
			mode = 0o755
		}
		dest, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
		if err != nil {
			source.Close()
			return err
		}
		_, copyErr := io.Copy(dest, source)
		closeErr := dest.Close()
		source.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func extractTarGz(ctx context.Context, archivePath string, target string) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		path, err := safeArchivePath(target, header.Name)
		if err != nil {
			return err
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(header.Mode).Perm()
			if mode == 0 {
				mode = 0o755
			}
			dest, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(dest, reader)
			closeErr := dest.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		}
	}
}

func safeArchivePath(root string, name string) (string, error) {
	cleanRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	path, err := filepath.Abs(filepath.Join(cleanRoot, filepath.FromSlash(name)))
	if err != nil {
		return "", err
	}
	prefix := cleanRoot + string(os.PathSeparator)
	if path != cleanRoot && !strings.HasPrefix(strings.ToLower(path), strings.ToLower(prefix)) {
		return "", fmt.Errorf("unsafe IQ-TREE archive path %q", name)
	}
	return path, nil
}

func findExecutable(root string) (string, error) {
	wanted := executableName()
	var found string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.EqualFold(entry.Name(), wanted) {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if found == "" {
		return "", fmt.Errorf("official IQ-TREE archive does not contain %s", wanted)
	}
	return found, nil
}

func copyDirectory(source string, target string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		destination := filepath.Join(target, relative)
		if entry.IsDir() {
			return os.MkdirAll(destination, 0o755)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		input, err := os.Open(path)
		if err != nil {
			return err
		}
		output, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
		if err != nil {
			input.Close()
			return err
		}
		_, copyErr := io.Copy(output, input)
		inputCloseErr := input.Close()
		outputCloseErr := output.Close()
		if copyErr != nil {
			return copyErr
		}
		if inputCloseErr != nil {
			return inputCloseErr
		}
		return outputCloseErr
	})
}

func compareVersions(a string, b string) int {
	parse := func(value string) []int {
		parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(value), "v"), ".")
		out := make([]int, len(parts))
		for i, part := range parts {
			fmt.Sscanf(part, "%d", &out[i])
		}
		return out
	}
	left, right := parse(a), parse(b)
	for i := 0; i < len(left) || i < len(right); i++ {
		var l, r int
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		if l < r {
			return -1
		}
		if l > r {
			return 1
		}
	}
	return 0
}
