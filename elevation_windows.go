//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	seeMaskNoCloseProcess = 0x00000040
	seeMaskNoAsync        = 0x00000100
	seeMaskFlagNoUI       = 0x00000400
)

// SHELLEXECUTEINFOW provides the process handle that ShellExecuteW omits.
type shellExecuteInfo struct {
	Size       uint32
	Mask       uint32
	Window     windows.Handle
	Verb       *uint16
	File       *uint16
	Parameters *uint16
	Directory  *uint16
	Show       int32
	Instance   windows.Handle
	IDList     uintptr
	Class      *uint16
	ClassKey   windows.Handle
	HotKey     uint32
	Icon       windows.Handle
	Process    windows.Handle
}

var shellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

func retryElevated(_ context.Context, _ []string, cause error) error {
	return cause
}

func runElevatedMSI(executable string, args []string) error {
	process, err := startElevatedMSI(executable, args)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return fmt.Errorf("administrator approval for Windows Installer was canceled: %w", err)
	}

	if err != nil {
		return fmt.Errorf("elevate Windows Installer: %w", err)
	}

	defer windows.CloseHandle(process)

	event, err := windows.WaitForSingleObject(process, uint32(InstallCommandTimeout.Milliseconds()))
	if err != nil {
		return fmt.Errorf("wait for Windows Installer: %w", err)
	}

	if event != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("timed out after %s; elevated Windows Installer may still be running", InstallCommandTimeout)
	}

	var code uint32

	err = windows.GetExitCodeProcess(process, &code)
	if err != nil {
		return fmt.Errorf("read Windows Installer exit code: %w", err)
	}

	if code == 0 {
		return nil
	}

	return msiExitError(int(code), fmt.Errorf("msiexec.exe exited with code %d: %w", code, windows.Errno(code)))
}

func startElevatedMSI(executable string, args []string) (windows.Handle, error) {
	file, err := windows.UTF16PtrFromString(executable)
	if err != nil {
		return 0, err
	}

	directory, err := windows.UTF16PtrFromString(filepath.Dir(executable))
	if err != nil {
		return 0, err
	}

	parameters, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
	if err != nil {
		return 0, err
	}

	// ShellExecuteEx can invoke COM shell extensions on the calling thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	err = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if err != nil && !errors.Is(err, windows.Errno(windows.S_FALSE)) {
		return 0, err
	}

	defer windows.CoUninitialize()

	verb, _ := windows.UTF16PtrFromString("runas")

	info := shellExecuteInfo{
		Size:       uint32(unsafe.Sizeof(shellExecuteInfo{})),
		Mask:       seeMaskNoCloseProcess | seeMaskNoAsync | seeMaskFlagNoUI,
		Verb:       verb,
		File:       file,
		Parameters: parameters,
		Directory:  directory,
		Show:       windows.SW_HIDE,
	}

	success, _, err := shellExecuteEx.Call(uintptr(unsafe.Pointer(&info)))
	if success == 0 {
		return 0, err
	}

	if info.Process == 0 {
		return 0, errors.New("no process handle returned for Windows Installer")
	}

	return info.Process, nil
}
