//go:build windows

package main

import (
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func (pkg *Package) checkPermissions(_ bool) error {
	if pkg.Definition.Name != "rio" || pkg.Target.Installer != "msi" {
		return nil
	}

	// A non-elevated caller cannot probe Program Files for write access.
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return fmt.Errorf("check whether Rio is running: %w", err)
	}

	defer windows.CloseHandle(snapshot)

	var entry windows.ProcessEntry32

	entry.Size = uint32(unsafe.Sizeof(entry))

	err = windows.Process32First(snapshot, &entry)

	for err == nil {
		if strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "rio.exe") {
			return errors.New("close all Rio windows and retry from another terminal")
		}

		err = windows.Process32Next(snapshot, &entry)
	}

	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return fmt.Errorf("check whether Rio is running: %w", err)
	}

	return nil
}

func checkDestinationPermissions(_ string) error {
	return nil
}
