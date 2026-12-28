package iqtree

import "testing"

func TestSelectAssetForSupportedPlatforms(t *testing.T) {
	release := Release{Tag: "v3.1.4", Assets: []Asset{
		{Name: "iqtree-3.1.4-Windows.zip"},
		{Name: "iqtree-3.1.4-Linux-intel.tar.gz"},
		{Name: "iqtree-3.1.4-Linux-arm.tar.gz"},
		{Name: "iqtree-3.1.4-macOS-intel.zip"},
		{Name: "iqtree-3.1.4-macOS-arm.zip"},
	}}
	for _, test := range []struct{ goos, goarch, suffix string }{
		{"windows", "amd64", "Windows.zip"}, {"linux", "amd64", "Linux-intel.tar.gz"}, {"linux", "arm64", "Linux-arm.tar.gz"}, {"darwin", "amd64", "macOS-intel.zip"}, {"darwin", "arm64", "macOS-arm.zip"},
	} {
		asset, err := SelectAsset(release, test.goos, test.goarch)
		if err != nil {
			t.Fatalf("%s/%s: %v", test.goos, test.goarch, err)
		}
		if len(asset.Name) < len(test.suffix) || asset.Name[len(asset.Name)-len(test.suffix):] != test.suffix {
			t.Fatalf("asset for %s/%s = %q", test.goos, test.goarch, asset.Name)
		}
	}
	if _, err := SelectAsset(release, "windows", "arm64"); err == nil {
		t.Fatal("windows/arm64 should be unsupported without an official asset")
	}
}

func TestCompareVersions(t *testing.T) {
	if compareVersions("3.1.3", "3.1.4") >= 0 {
		t.Fatal("3.1.3 should be older than 3.1.4")
	}
	if compareVersions("v3.1.4", "3.1.4") != 0 {
		t.Fatal("v prefix should be ignored")
	}
	if compareVersions("3.2", "3.1.4") <= 0 {
		t.Fatal("3.2 should be newer than 3.1.4")
	}
}
