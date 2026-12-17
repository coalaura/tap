//go:build windows

package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	machineEnvironment = `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`
	managedPaths       = `Software\coalaura\Tap\Paths`
	hwndBroadcast      = 0xffff
	wmSettingChange    = 0x001a
	smtoAbortIfHung    = 0x0002
)

var (
	pathMutex          sync.Mutex
	sendMessageTimeout = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW")
)

func (pkg *Package) updatePath(install bool) error {
	directory := filepath.Dir(pkg.Path)

	// Parallel installs share one registry value. Notify other processes outside the lock.
	pathMutex.Lock()
	changed, err := updateUserPath(directory, install)
	pathMutex.Unlock()

	if changed {
		notifyEnvironmentChange()

		log.Subf("%s: updated user PATH; open a new terminal to pick up the change\n", pkg.Name())
	}

	if err != nil {
		return fmt.Errorf("updating user PATH for %s: %w", directory, err)
	}

	return nil
}

func updateUserPath(directory string, install bool) (bool, error) {
	if strings.Contains(directory, ";") {
		return false, errors.New("directory contains a PATH separator")
	}

	environment, _, err := registry.CreateKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, err
	}

	defer environment.Close()

	path, kind, err := readPath(environment)
	if err != nil {
		return false, err
	}

	if !install {
		return removeUserPath(environment, path, kind, directory)
	}

	if containsDirectory(path, directory) {
		return false, nil
	}

	// An MSI may have just updated the machine PATH, before our process can see it.
	machine, err := registry.OpenKey(registry.LOCAL_MACHINE, machineEnvironment, registry.QUERY_VALUE)
	if err != nil {
		return false, err
	}

	defer machine.Close()

	systemPath, _, err := readPath(machine)
	if err != nil || containsDirectory(systemPath, directory) {
		return false, err
	}

	managed, _, err := registry.CreateKey(registry.CURRENT_USER, managedPaths, registry.SET_VALUE)
	if err != nil {
		return false, err
	}

	defer managed.Close()

	// Record the exact spelling so uninstall can leave user edits alone.
	err = managed.SetStringValue(directory, directory)
	if err != nil {
		return false, err
	}

	if path != "" && !strings.HasSuffix(path, ";") {
		path += ";"
	}

	err = writePath(environment, path+directory, kind)
	if err != nil {
		return false, errors.Join(err, managed.DeleteValue(directory))
	}

	return true, nil
}

func removeUserPath(environment registry.Key, path string, kind uint32, directory string) (bool, error) {
	managed, err := registry.OpenKey(registry.CURRENT_USER, managedPaths, registry.QUERY_VALUE|registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	defer managed.Close()

	entry, _, err := managed.GetStringValue(directory)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}

	if err != nil || !strings.EqualFold(entry, directory) {
		return false, err
	}

	// Shared directories can also contain Tap itself or commands installed outside Tap.
	inUse, err := hasCommands(directory)
	if err != nil || inUse {
		return false, err
	}

	updated := removePathEntry(path, entry)
	if updated != path {
		err = writePath(environment, updated, kind)
		if err != nil {
			return false, err
		}
	}

	return updated != path, managed.DeleteValue(directory)
}

func readPath(key registry.Key) (string, uint32, error) {
	path, kind, err := key.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		return "", registry.EXPAND_SZ, nil
	}

	return path, kind, err
}

func writePath(key registry.Key, path string, kind uint32) error {
	if path == "" {
		return key.DeleteValue("Path")
	}

	if kind == registry.EXPAND_SZ {
		return key.SetExpandStringValue("Path", path)
	}

	return key.SetStringValue("Path", path)
}

func containsDirectory(path, directory string) bool {
	expanded, err := registry.ExpandString(path)
	if err != nil {
		expanded = path
	}

	for _, entry := range filepath.SplitList(expanded) {
		if strings.EqualFold(filepath.Clean(strings.TrimSpace(entry)), directory) {
			return true
		}
	}

	return false
}

func notifyEnvironmentChange() {
	// Explorer uses this notification to refresh the environment inherited by new processes.
	name, _ := windows.UTF16PtrFromString("Environment")
	sendMessageTimeout.Call(hwndBroadcast, wmSettingChange, 0, uintptr(unsafe.Pointer(name)), smtoAbortIfHung, 1000, 0)
}
