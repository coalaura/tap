package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/coalaura/plain/ansi"
	"github.com/coalaura/semver"
)

const (
	VersionCommandTimeout = 30 * time.Second
	InstallCommandTimeout = 15 * time.Minute
)

func (pkg *Package) ResolveCurrentVersion() (semver.SemVer, error) {
	for index := range len(pkg.Definition.Companions) + 1 {
		path := pkg.BinaryPath(index)

		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			return semver.NewEmptySemVer(), nil
		}

		if err != nil {
			return semver.Invalid, err
		}

		if !info.Mode().IsRegular() {
			return semver.Invalid, fmt.Errorf("%s is not a regular file", path)
		}
	}

	version, err := pkg.ResolveBinaryVersion(pkg.Path)
	if err != nil || !pkg.hasInstallerRevision() {
		return version, err
	}

	release, err := pkg.InstalledRelease()
	if err != nil {
		return semver.Invalid, err
	}

	if !pkg.binaryVersion(release).Equal(version) {
		return semver.Invalid, errors.New("installed binary does not match the recorded installer release")
	}

	return release, nil
}

func (pkg *Package) ResolveBinaryVersion(path string) (semver.SemVer, error) {
	switch pkg.Definition.Source {
	case "msvc":
		root := msvcRoot(path)

		launchers, err := msvcLaunchers(root, true)
		if err != nil {
			return semver.Invalid, err
		}

		if len(launchers) != len(msvcTools) {
			return semver.NewEmptySemVer(), nil
		}

		return installedMSVCVersion(root)
	case "pace":
		// PACE cannot run its version command without an exactly matching Go installation.
		return ResolveGoBuildVersion(path)
	}

	return ResolveBinaryVersion(path, pkg.Definition.Args)
}

func (pkg *Package) ValidateBinary(path string, expected semver.SemVer) error {
	expected = pkg.binaryVersion(expected)

	version, err := pkg.ResolveBinaryVersion(path)
	if err != nil {
		return err
	}

	if !version.Equal(expected) {
		return fmt.Errorf("expected version %s, got %s", expected, version)
	}

	return nil
}

func ResolveBinaryVersion(path string, args []string) (semver.SemVer, error) {
	ctx, cancel := context.WithTimeout(context.Background(), VersionCommandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, path, args...)

	out, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return semver.Invalid, fmt.Errorf("version command %q timed out after %s", cmd.String(), VersionCommandTimeout)
		}

		return semver.Invalid, describeCommandError("version command", cmd, err, out)
	}

	out = bytes.TrimSpace(ansi.StripANSI(out))

	if isDevVersionOutput(out) {
		return semver.NewEmptySemVer(), nil
	}

	versionText := findVersion(out)
	if len(versionText) == 0 {
		return semver.Invalid, errors.New("version not found")
	}

	version, err := semver.ParseSemVer(string(versionText), false)
	if err != nil {
		return semver.Invalid, err
	}

	return version, nil
}

func ValidateBinary(path string, args []string, expected semver.SemVer) error {
	version, err := ResolveBinaryVersion(path, args)
	if err != nil {
		return err
	}

	if !version.Equal(expected) {
		return fmt.Errorf("expected version %s, got %s", expected, version)
	}

	return nil
}

func RunCommandOrError(bin string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), InstallCommandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)

	out, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("%s timed out after %s", bin, InstallCommandTimeout)
		}

		return describeCommandError("command", cmd, err, out)
	}

	return nil
}

func isDevVersionOutput(output []byte) bool {
	output = bytes.TrimSpace(output)
	if bytes.ContainsAny(output, "\r\n") {
		return false
	}

	var (
		fields [3][]byte
		count  = 0
	)

	for field := range bytes.FieldsSeq(output) {
		if count == len(fields) {
			return false
		}

		fields[count] = field
		count++
	}

	if count == 0 || !bytes.Equal(fields[count-1], []byte("dev")) {
		return false
	}

	return count == 1 || bytes.Equal(fields[count-2], []byte("version"))
}

func findVersion(output []byte) []byte {
	for start := range len(output) {
		if !isVersionDigit(output[start]) || start > 0 && (isVersionDigit(output[start-1]) || output[start-1] == '.') {
			continue
		}

		end := start

		for end < len(output) && isVersionDigit(output[end]) {
			end++
		}

		if end == len(output) || output[end] != '.' {
			continue
		}

		end++
		minorStart := end

		for end < len(output) && isVersionDigit(output[end]) {
			end++
		}

		if end == minorStart {
			continue
		}

		if end < len(output) && output[end] == '.' {
			end++
			patchStart := end

			for end < len(output) && isVersionDigit(output[end]) {
				end++
			}

			if end == patchStart {
				continue
			}
		}

		if end < len(output) && output[end] == '.' {
			continue
		}

		return output[start:end]
	}

	return nil
}

func isVersionDigit(ch byte) bool {
	return ch >= '0' && ch <= '9'
}
