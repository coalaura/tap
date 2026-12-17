package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/coalaura/semver"
)

func (pkg *Package) Repository() string {
	if pkg.Target.Repository != "" {
		return pkg.Target.Repository
	}

	return pkg.Definition.Repository
}

func (pkg *Package) hasInstallerRevision() bool {
	return strings.HasSuffix(pkg.Target.Tag, "-{revision}")
}

func (pkg *Package) releaseTag(version string) string {
	if pkg.Target.Tag == "" {
		return pkg.Definition.Prefix + version
	}

	binaryVersion, revision, _ := strings.Cut(version, "-")
	replacer := strings.NewReplacer("{version}", binaryVersion, "{revision}", revision)

	return replacer.Replace(pkg.Target.Tag)
}

func (pkg *Package) parseReleaseTag(tag string) (semver.SemVer, error) {
	prefix := pkg.Definition.Prefix

	if pkg.Target.Tag != "" {
		prefix, _, _ = strings.Cut(pkg.Target.Tag, "{version}")
	}

	version, found := strings.CutPrefix(tag, prefix)
	if !found {
		return semver.Invalid, errors.New("tag prefix does not match")
	}

	return pkg.parseReleaseVersion(version)
}

func (pkg *Package) parseRequestedTag(tag string) (semver.SemVer, error) {
	var (
		version     semver.SemVer
		err         error
		resolvedTag string
	)

	switch pkg.Definition.Source {
	case "go":
		version, err = ParseVersionTag(tag, "go")
		resolvedTag = "go" + version.String()
	case "msvc":
		return semver.Invalid, errors.New("msvc only supports the current VS 2022 channel release")
	case "zig":
		version, err = ParseVersionTag(tag, "")
		resolvedTag = version.String()
	default:
		version, err = pkg.parseReleaseTag(tag)
		resolvedTag = pkg.releaseTag(version.String())
	}

	if err != nil {
		return semver.Invalid, err
	}

	if version.Prefix != 0 {
		return semver.Invalid, errors.New("unexpected extra version prefix")
	}

	// Downloads and elevated installs reconstruct tags from the resolved version.
	if resolvedTag != tag {
		return semver.Invalid, fmt.Errorf("tag must match the package release format %q", resolvedTag)
	}

	return version, nil
}

func (pkg *Package) parseReleaseVersion(value string) (semver.SemVer, error) {
	if !pkg.hasInstallerRevision() {
		return semver.ParseSemVer(value, false)
	}

	binaryVersion, revision, found := strings.Cut(value, "-")
	if !found || revision == "" || revision[0] == '0' {
		return semver.Invalid, errors.New("release requires a positive installer revision")
	}

	for _, character := range revision {
		if character < '0' || character > '9' {
			return semver.Invalid, errors.New("invalid installer revision")
		}
	}

	_, err := strconv.ParseUint(revision, 10, 64)
	if err != nil {
		return semver.Invalid, fmt.Errorf("invalid installer revision: %w", err)
	}

	version, err := semver.ParseSemVer(binaryVersion, false)
	if err != nil {
		return semver.Invalid, err
	}

	// The numeric suffix orders installer releases; the executable reports only the base version.
	version.Suffix = "-" + revision

	return version, nil
}

func (pkg *Package) binaryVersion(version semver.SemVer) semver.SemVer {
	if pkg.hasInstallerRevision() {
		version.Suffix = ""
	}

	return version
}
