//go:build windows

package appfs

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	fileDialogOptionNoChangeDir      = 0x00000008
	fileDialogOptionPickFolders      = 0x00000020
	fileDialogOptionForceFileSystem  = 0x00000040
	fileDialogOptionAllowMultiSelect = 0x00000200
	fileDialogOptionPathMustExist    = 0x00000800
	shellItemFileSystemPath          = 0x80058000
	hresultSFalse                    = 0x00000001
	hresultCancelled                 = 0x800704C7
)

var (
	clsidFileOpenDialog = windows.GUID{Data1: 0xdc1c5a9c, Data2: 0xe88a, Data3: 0x4dde, Data4: [8]byte{0xa5, 0xa1, 0x60, 0xf8, 0x2a, 0x20, 0xae, 0xf7}}
	iidIFileOpenDialog  = windows.GUID{Data1: 0xd57c7288, Data2: 0xd4ad, Data3: 0x4768, Data4: [8]byte{0xbe, 0x02, 0x9d, 0x96, 0x95, 0x32, 0xd9, 0x60}}
	iidIShellItem       = windows.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee, Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}

	modOle32  = windows.NewLazySystemDLL("ole32.dll")
	modShell  = windows.NewLazySystemDLL("shell32.dll")
	modUser32 = windows.NewLazySystemDLL("user32.dll")

	procCoCreateInstance            = modOle32.NewProc("CoCreateInstance")
	procSHCreateItemFromParsingName = modShell.NewProc("SHCreateItemFromParsingName")
	procGetForegroundWindow         = modUser32.NewProc("GetForegroundWindow")
)

type iFileOpenDialog struct {
	vtbl *iFileOpenDialogVtbl
}

type iFileOpenDialogVtbl struct {
	queryInterface   uintptr
	addRef           uintptr
	release          uintptr
	show             uintptr
	setFileTypes     uintptr
	setFileTypeIndex uintptr
	getFileTypeIndex uintptr
	advise           uintptr
	unadvise         uintptr
	setOptions       uintptr
	getOptions       uintptr
	setDefaultFolder uintptr
	setFolder        uintptr
	getFolder        uintptr
	getCurrentSelect uintptr
	setFileName      uintptr
	getFileName      uintptr
	setTitle         uintptr
	setOkButtonLabel uintptr
	setFileNameLabel uintptr
	getResult        uintptr
	addPlace         uintptr
	setDefaultExt    uintptr
	close            uintptr
	setClientGuid    uintptr
	clearClientData  uintptr
	setFilter        uintptr
	getResults       uintptr
	getSelectedItems uintptr
}

type iShellItem struct {
	vtbl *iShellItemVtbl
}

type iShellItemVtbl struct {
	queryInterface uintptr
	addRef         uintptr
	release        uintptr
	bindToHandler  uintptr
	getParent      uintptr
	getDisplayName uintptr
	getAttributes  uintptr
	compare        uintptr
}

type iShellItemArray struct {
	vtbl *iShellItemArrayVtbl
}

type iShellItemArrayVtbl struct {
	queryInterface             uintptr
	addRef                     uintptr
	release                    uintptr
	bindToHandler              uintptr
	getPropertyStore           uintptr
	getPropertyDescriptionList uintptr
	getAttributes              uintptr
	getCount                   uintptr
	getItemAt                  uintptr
	enumItems                  uintptr
}

func selectFolderSystem(title string, defaultDir string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Select export folder"
	}
	selected, err := selectPathWindowsNative(title, defaultDir, true)
	if err == nil || errors.Is(err, ErrFolderSelectionCancelled) {
		return selected, err
	}
	return selectFolderWindowsPowerShell(title, defaultDir)
}

func selectFileSystem(title string, defaultDir string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Open file"
	}
	selected, err := selectPathWindowsNative(title, defaultDir, false)
	if err == nil || errors.Is(err, ErrFileSelectionCancelled) {
		return selected, err
	}
	return selectFileWindowsPowerShell(title, defaultDir)
}

func selectFilesSystem(title string, defaultDir string) ([]string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Open files"
	}
	selected, err := selectFilesWindowsNative(title, defaultDir)
	if err == nil || errors.Is(err, ErrFileSelectionCancelled) {
		return selected, err
	}
	return selectFilesWindowsPowerShell(title, defaultDir)
}

func selectFilesWindowsNative(title string, defaultDir string) ([]string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	coInitialized, err := initializeWindowsDialogCOM()
	if err != nil {
		return nil, err
	}
	if coInitialized {
		defer windows.CoUninitialize()
	}
	dialog, err := createWindowsFileDialog(title, defaultDir, false, true)
	if err != nil {
		return nil, err
	}
	defer dialog.release()
	if err := dialog.show(foregroundWindow()); err != nil {
		if isCancelledHResult(err) {
			return nil, ErrFileSelectionCancelled
		}
		return nil, err
	}
	results, err := dialog.getResults()
	if err != nil {
		return nil, err
	}
	defer results.release()
	count, err := results.count()
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, count)
	for index := uint32(0); index < count; index++ {
		item, itemErr := results.itemAt(index)
		if itemErr != nil {
			return nil, itemErr
		}
		path, pathErr := item.fileSystemPath()
		item.release()
		if pathErr != nil {
			return nil, pathErr
		}
		paths = append(paths, strings.TrimSpace(path))
	}
	return paths, nil
}

func initializeWindowsDialogCOM() (bool, error) {
	coErr := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if coErr == nil {
		return true, nil
	}
	if errno, ok := coErr.(windows.Errno); ok && uintptr(errno) == hresultSFalse {
		return true, nil
	}
	if errno, ok := coErr.(windows.Errno); ok && uintptr(errno) == uintptr(windows.RPC_E_CHANGED_MODE) {
		return false, nil
	}
	return false, fmt.Errorf("initialize COM for Windows file picker: %w", coErr)
}

func createWindowsFileDialog(title string, defaultDir string, pickFolder bool, multiSelect bool) (*iFileOpenDialog, error) {
	var dialog *iFileOpenDialog
	if err := hresultError(procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidFileOpenDialog)),
		0,
		uintptr(windows.CLSCTX_INPROC_SERVER),
		uintptr(unsafe.Pointer(&iidIFileOpenDialog)),
		uintptr(unsafe.Pointer(&dialog)),
	)); err != nil {
		return nil, fmt.Errorf("create Windows file picker: %w", err)
	}
	if dialog == nil {
		return nil, fmt.Errorf("create Windows file picker: empty dialog")
	}
	fail := func(err error) (*iFileOpenDialog, error) {
		dialog.release()
		return nil, err
	}
	var options uint32
	if err := dialog.getOptions(&options); err != nil {
		return fail(err)
	}
	options |= fileDialogOptionForceFileSystem | fileDialogOptionPathMustExist | fileDialogOptionNoChangeDir
	if pickFolder {
		options |= fileDialogOptionPickFolders
	}
	if multiSelect {
		options |= fileDialogOptionAllowMultiSelect
	}
	if err := dialog.setOptions(options); err != nil {
		return fail(err)
	}
	if titlePtr, err := windows.UTF16PtrFromString(title); err == nil {
		if err := dialog.setTitle(titlePtr); err != nil {
			return fail(err)
		}
	}
	if folder, err := shellItemFromPath(defaultDir); err == nil && folder != nil {
		_ = dialog.setFolder(folder)
		folder.release()
	}
	return dialog, nil
}

func selectPathWindowsNative(title string, defaultDir string, pickFolder bool) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	coErr := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	coInitialized := coErr == nil
	if coErr != nil {
		if errno, ok := coErr.(windows.Errno); ok && uintptr(errno) == hresultSFalse {
			coInitialized = true
		} else if errno, ok := coErr.(windows.Errno); !ok || uintptr(errno) != uintptr(windows.RPC_E_CHANGED_MODE) {
			return "", fmt.Errorf("initialize COM for Windows folder picker: %w", coErr)
		}
	}
	if coInitialized {
		defer windows.CoUninitialize()
	}

	var dialog *iFileOpenDialog
	if err := hresultError(procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidFileOpenDialog)),
		0,
		uintptr(windows.CLSCTX_INPROC_SERVER),
		uintptr(unsafe.Pointer(&iidIFileOpenDialog)),
		uintptr(unsafe.Pointer(&dialog)),
	)); err != nil {
		return "", fmt.Errorf("create Windows folder picker: %w", err)
	}
	if dialog == nil {
		return "", fmt.Errorf("create Windows folder picker: empty dialog")
	}
	defer dialog.release()

	var options uint32
	if err := dialog.getOptions(&options); err != nil {
		return "", err
	}
	options |= fileDialogOptionForceFileSystem | fileDialogOptionPathMustExist | fileDialogOptionNoChangeDir
	if pickFolder {
		options |= fileDialogOptionPickFolders
	}
	if err := dialog.setOptions(options); err != nil {
		return "", err
	}
	if titlePtr, err := windows.UTF16PtrFromString(title); err == nil {
		if err := dialog.setTitle(titlePtr); err != nil {
			return "", err
		}
	}
	if folder, err := shellItemFromPath(defaultDir); err == nil && folder != nil {
		_ = dialog.setFolder(folder)
		folder.release()
	}

	if err := dialog.show(foregroundWindow()); err != nil {
		if isCancelledHResult(err) {
			if pickFolder {
				return "", ErrFolderSelectionCancelled
			}
			return "", ErrFileSelectionCancelled
		}
		return "", err
	}
	result, err := dialog.getResult()
	if err != nil {
		return "", err
	}
	defer result.release()
	path, err := result.fileSystemPath()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(path), nil
}

func selectFolderWindowsPowerShell(title string, defaultDir string) (string, error) {
	powershell, err := exec.LookPath("powershell.exe")
	if err != nil {
		powershell, err = exec.LookPath("powershell")
		if err != nil {
			return "", err
		}
	}
	script := strings.Join([]string{
		`[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)`,
		`Add-Type -AssemblyName System.Windows.Forms`,
		`$dialog = New-Object System.Windows.Forms.FolderBrowserDialog`,
		`$dialog.Description = $env:PHGO_PICKER_TITLE`,
		`$dialog.SelectedPath = $env:PHGO_PICKER_DEFAULT`,
		`$dialog.ShowNewFolderButton = $true`,
		`$result = $dialog.ShowDialog()`,
		`if ($result -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Out.Write($dialog.SelectedPath); exit 0 }`,
		`exit 2`,
	}, "; ")
	out, err := windowsPowerShellPickerCommand(powershell, script, title, defaultDir).CombinedOutput()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 2 {
			return "", ErrFolderSelectionCancelled
		}
		return "", fmt.Errorf("open Windows folder picker: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func selectFileWindowsPowerShell(title string, defaultDir string) (string, error) {
	powershell, err := exec.LookPath("powershell.exe")
	if err != nil {
		powershell, err = exec.LookPath("powershell")
		if err != nil {
			return "", err
		}
	}
	script := strings.Join([]string{
		`[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)`,
		`Add-Type -AssemblyName System.Windows.Forms`,
		`$dialog = New-Object System.Windows.Forms.OpenFileDialog`,
		`$dialog.Title = $env:PHGO_PICKER_TITLE`,
		`$dialog.InitialDirectory = $env:PHGO_PICKER_DEFAULT`,
		`$dialog.CheckFileExists = $true`,
		`$dialog.CheckPathExists = $true`,
		`$dialog.Multiselect = $false`,
		`$result = $dialog.ShowDialog()`,
		`if ($result -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Out.Write($dialog.FileName); exit 0 }`,
		`exit 2`,
	}, "; ")
	out, err := windowsPowerShellPickerCommand(powershell, script, title, defaultDir).CombinedOutput()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 2 {
			return "", ErrFileSelectionCancelled
		}
		return "", fmt.Errorf("open Windows file picker: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func selectFilesWindowsPowerShell(title string, defaultDir string) ([]string, error) {
	powershell, err := exec.LookPath("powershell.exe")
	if err != nil {
		powershell, err = exec.LookPath("powershell")
		if err != nil {
			return nil, err
		}
	}
	script := strings.Join([]string{
		`[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)`,
		`Add-Type -AssemblyName System.Windows.Forms`,
		`$dialog = New-Object System.Windows.Forms.OpenFileDialog`,
		`$dialog.Title = $env:PHGO_PICKER_TITLE`,
		`$dialog.InitialDirectory = $env:PHGO_PICKER_DEFAULT`,
		`$dialog.CheckFileExists = $true`,
		`$dialog.CheckPathExists = $true`,
		`$dialog.Multiselect = $true`,
		`$result = $dialog.ShowDialog()`,
		`if ($result -eq [System.Windows.Forms.DialogResult]::OK) { $dialog.FileNames | ForEach-Object { [Console]::Out.WriteLine($_) }; exit 0 }`,
		`exit 2`,
	}, "; ")
	out, err := windowsPowerShellPickerCommand(powershell, script, title, defaultDir).CombinedOutput()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 2 {
			return nil, ErrFileSelectionCancelled
		}
		return nil, fmt.Errorf("open Windows multi-file picker: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == '\r' || r == '\n' }), nil
}

func windowsPowerShellPickerCommand(powershell string, script string, title string, defaultDir string) *exec.Cmd {
	cmd := exec.Command(powershell, "-NoProfile", "-STA", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.Env = append(os.Environ(), "PHGO_PICKER_TITLE="+title, "PHGO_PICKER_DEFAULT="+defaultDir)
	return cmd
}

func (d *iFileOpenDialog) release() {
	syscall.SyscallN(d.vtbl.release, uintptr(unsafe.Pointer(d)))
}

func (d *iFileOpenDialog) show(owner windows.Handle) error {
	return hresultError(syscall.SyscallN(d.vtbl.show, uintptr(unsafe.Pointer(d)), uintptr(owner)))
}

func (d *iFileOpenDialog) getOptions(options *uint32) error {
	return hresultError(syscall.SyscallN(d.vtbl.getOptions, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(options))))
}

func (d *iFileOpenDialog) setOptions(options uint32) error {
	return hresultError(syscall.SyscallN(d.vtbl.setOptions, uintptr(unsafe.Pointer(d)), uintptr(options)))
}

func (d *iFileOpenDialog) setTitle(title *uint16) error {
	return hresultError(syscall.SyscallN(d.vtbl.setTitle, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(title))))
}

func (d *iFileOpenDialog) setFolder(folder *iShellItem) error {
	return hresultError(syscall.SyscallN(d.vtbl.setFolder, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(folder))))
}

func (d *iFileOpenDialog) getResult() (*iShellItem, error) {
	var item *iShellItem
	if err := hresultError(syscall.SyscallN(d.vtbl.getResult, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&item)))); err != nil {
		return nil, err
	}
	return item, nil
}

func (d *iFileOpenDialog) getResults() (*iShellItemArray, error) {
	var items *iShellItemArray
	if err := hresultError(syscall.SyscallN(d.vtbl.getResults, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&items)))); err != nil {
		return nil, err
	}
	if items == nil {
		return nil, fmt.Errorf("Windows file picker returned no items")
	}
	return items, nil
}

func shellItemFromPath(path string) (*iShellItem, error) {
	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var item *iShellItem
	if err := hresultError(procSHCreateItemFromParsingName.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		0,
		uintptr(unsafe.Pointer(&iidIShellItem)),
		uintptr(unsafe.Pointer(&item)),
	)); err != nil {
		return nil, err
	}
	return item, nil
}

func (i *iShellItem) release() {
	syscall.SyscallN(i.vtbl.release, uintptr(unsafe.Pointer(i)))
}

func (i *iShellItem) fileSystemPath() (string, error) {
	var raw *uint16
	if err := hresultError(syscall.SyscallN(i.vtbl.getDisplayName, uintptr(unsafe.Pointer(i)), shellItemFileSystemPath, uintptr(unsafe.Pointer(&raw)))); err != nil {
		return "", err
	}
	if raw == nil {
		return "", fmt.Errorf("Windows folder picker returned no path")
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(raw))
	return windows.UTF16PtrToString(raw), nil
}

func (a *iShellItemArray) release() {
	syscall.SyscallN(a.vtbl.release, uintptr(unsafe.Pointer(a)))
}

func (a *iShellItemArray) count() (uint32, error) {
	var count uint32
	if err := hresultError(syscall.SyscallN(a.vtbl.getCount, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&count)))); err != nil {
		return 0, err
	}
	return count, nil
}

func (a *iShellItemArray) itemAt(index uint32) (*iShellItem, error) {
	var item *iShellItem
	if err := hresultError(syscall.SyscallN(a.vtbl.getItemAt, uintptr(unsafe.Pointer(a)), uintptr(index), uintptr(unsafe.Pointer(&item)))); err != nil {
		return nil, err
	}
	if item == nil {
		return nil, fmt.Errorf("Windows file picker returned an empty item")
	}
	return item, nil
}

func foregroundWindow() windows.Handle {
	hwnd, _, _ := procGetForegroundWindow.Call()
	return windows.Handle(hwnd)
}

func hresultError(r1 uintptr, _ uintptr, _ error) error {
	if int32(r1) >= 0 {
		return nil
	}
	return windows.Errno(r1)
}

func isCancelledHResult(err error) bool {
	if err == nil {
		return false
	}
	if errno, ok := err.(windows.Errno); ok {
		return uintptr(errno) == hresultCancelled
	}
	return false
}
