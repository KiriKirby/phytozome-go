//go:build windows

package appfs

import (
	"runtime"
	"testing"

	"golang.org/x/sys/windows"
)

func TestCreateWindowsMultiFileDialog(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	coInitialized, err := initializeWindowsDialogCOM()
	if err != nil {
		t.Fatalf("initialize Windows file dialog COM: %v", err)
	}
	if coInitialized {
		defer windows.CoUninitialize()
	}
	dialog, err := createWindowsFileDialog("Open files", t.TempDir(), false, true)
	if err != nil {
		t.Fatalf("create multi-file dialog: %v", err)
	}
	dialog.release()
}
