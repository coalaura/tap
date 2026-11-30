package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/coalaura/semver"
)

func (pkg *Package) InstalledRelease() (semver.SemVer, error) {
	config, err := ReadConfig()
	if err != nil {
		return semver.Invalid, err
	}

	record := config.Packages[pkg.Definition.Name]
	if record.Release == "" {
		return semver.Invalid, fmt.Errorf("%s: installer release is unknown; uninstall it through Windows before installing with Tap", pkg.Name())
	}

	digest, err := binaryDigest(pkg.Path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return semver.Invalid, err
	}

	// Keep the MSI identity usable when its executable was deleted, but reject external replacements.
	if err == nil && digest != record.SHA256 {
		return semver.Invalid, errors.New("installed binary does not match the recorded installer release; uninstall it through Windows")
	}

	return pkg.parseReleaseVersion(record.Release)
}

func (pkg *Package) installMSIRelease(path string, version semver.SemVer) error {
	if pkg.hasInstallerRevision() {
		err := pkg.removePreviousMSI(version)
		if err != nil {
			return err
		}
	}

	return pkg.InstallMSI(path)
}

func (pkg *Package) removePreviousMSI(version semver.SemVer) error {
	installed, err := pkg.IsInstalled()
	if err != nil || !installed {
		return err
	}

	previous, err := pkg.InstalledRelease()
	if err != nil {
		return err
	}

	if previous.Equal(version) {
		return nil
	}

	// Same-version MSI rebuilds do not upgrade in place. Remove the exact previous release first.
	err = pkg.RemoveMSI()
	if err != nil {
		return err
	}

	return pkg.RemoveInstallationRecord()
}
