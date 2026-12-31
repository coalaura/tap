//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/coalaura/semver"
	"golang.org/x/sys/windows"
)

var msiMutex sync.Mutex

func (pkg *Package) InstallMSI(path string) error {
	return pkg.runMSI("/i", path)
}

func (pkg *Package) RemoveMSI() error {
	var (
		version semver.SemVer
		err     error
	)

	if pkg.hasInstallerRevision() {
		version, err = pkg.InstalledRelease()
	} else {
		version, err = ResolveBinaryVersion(pkg.Path, pkg.Definition.Args)
	}

	if err != nil {
		return err
	}

	path, err := pkg.Download(version)
	if err != nil {
		return err
	}

	defer os.Remove(path)

	return pkg.runMSI("/x", path)
}

func (pkg *Package) runMSI(action, path string) error {
	if pkg.Definition.Name != "rio" {
		return RunMSI(action, path)
	}

	// Rio may start after the preflight check. /norestart alone only suppresses machine reboots.
	return RunMSI(action, path, "MSIRESTARTMANAGERCONTROL=Disable")
}

func InstallGo(ver semver.SemVer) error {
	path, err := DownloadGoFile(ver)
	if err != nil {
		return err
	}

	defer os.Remove(path)

	return RunMSI("/i", path)
}

func InstallZig(ver semver.SemVer) error {
	path, err := DownloadZigFile(ver)
	if err != nil {
		return err
	}

	defer os.Remove(path)

	dstDir := filepath.Dir(GetZigBinaryPath())
	parent := filepath.Dir(dstDir)

	dir, err := os.MkdirTemp(parent, ".tap-zig-*")
	if err != nil {
		return err
	}

	defer os.RemoveAll(dir)

	extractStarted := time.Now()
	log.Subln("zig: extracting archive")

	err = ExtractZipFile(path, dir)
	if err != nil {
		return err
	}

	log.Subf("zig: extracted archive in %s\n", time.Since(extractStarted).Round(time.Millisecond))

	srcDir := filepath.Join(dir, fmt.Sprintf("zig-x86_64-windows-%s", ver.String()))

	err = ValidateBinary(filepath.Join(srcDir, "zig.exe"), []string{"version"}, ver)
	if err != nil {
		return err
	}

	return ReplaceDirectory(srcDir, dstDir)
}

func RemoveGo() error {
	version, err := ResolveBinaryVersion(GetGoBinaryPath(), []string{"version"})
	if err != nil {
		return err
	}

	// Use the matching MSI so Windows Installer also removes its registration and PATH entries.
	path, err := DownloadGoFile(version)
	if err != nil {
		return err
	}

	defer os.Remove(path)

	return RunMSI("/x", path)
}

func RunMSI(action, path string, properties ...string) error {
	// Windows Installer only permits one installation transaction at a time.
	msiMutex.Lock()
	defer msiMutex.Unlock()

	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}

	executable := filepath.Join(system, "msiexec.exe")
	args := append([]string{action, path, "/qn", "/norestart"}, properties...)

	// /a extracts the MSVC SDK to a user-writable directory.
	machineWide := action == "/i" || action == "/x"
	if machineWide && !windows.GetCurrentProcessToken().IsElevated() {
		log.Subln("requesting administrator approval for Windows Installer")

		return runElevatedMSI(executable, args)
	}

	err = RunCommandOrError(executable, args...)

	exitError, exited := errors.AsType[*exec.ExitError](err)
	if !exited {
		return err
	}

	return msiExitError(exitError.ExitCode(), err)
}

func msiExitError(code int, cause error) error {
	switch code {
	case int(windows.ERROR_SUCCESS_REBOOT_REQUIRED):
		log.Warnln("done; restart required")

		return nil
	case int(windows.ERROR_INSTALL_PACKAGE_REJECTED):
		return fmt.Errorf("%w; ask your administrator to check Windows Installer policies", cause)
	}

	return cause
}
