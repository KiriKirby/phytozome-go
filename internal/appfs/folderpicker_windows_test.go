//go:build windows

package appfs

import (
	"runtime"
	"strings"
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

func TestWindowsPowerShellPickerCommandKeepsValuesOutOfScriptArguments(t *testing.T) {
	title := `Open "FASTA"; exit 99; # 中文`
	defaultDir := `C:\Users\Example User\OneDrive - University\研究\input's files`
	cmd := windowsPowerShellPickerCommand("powershell.exe", `Write-Output $env:PHGO_PICKER_TITLE`, title, defaultDir)
	for _, arg := range cmd.Args {
		if arg == title || arg == defaultDir {
			t.Fatalf("picker value leaked into PowerShell arguments: %#v", cmd.Args)
		}
	}
	joinedEnv := strings.Join(cmd.Env, "\n")
	if !strings.Contains(joinedEnv, "PHGO_PICKER_TITLE="+title) {
		t.Fatalf("title missing from command environment")
	}
	if !strings.Contains(joinedEnv, "PHGO_PICKER_DEFAULT="+defaultDir) {
		t.Fatalf("default directory missing from command environment")
	}
}
