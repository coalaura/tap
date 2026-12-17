package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/coalaura/semver"
	"github.com/coalaura/tap/internal/catalog"
)

type Package struct {
	Definition       *catalog.Package
	Target           catalog.Target
	Path             string
	Variant          string
	RequestedVersion semver.SemVer
}

func (pkg *Package) Get(ctx context.Context, force, dry bool) error {
	log.Infof("checking %s\n", pkg.Name())

	checkStarted := time.Now()

	local := semver.NewEmptySemVer()

	if !force {
		var err error

		local, err = pkg.ResolveCurrentVersion()
		if err != nil {
			return err
		}

		log.Subf("%s: current: %s\n", pkg.Name(), local)
	}

	remote := pkg.RequestedVersion
	explicit := remote.IsValid()
	label := "requested"

	if !explicit {
		var err error

		remote, err = pkg.FetchLatestVersion()
		if err != nil {
			return err
		}

		label = "latest"
	}

	if !force {
		variant, err := pkg.InstalledVariant()
		if err != nil {
			return err
		}

		satisfied := local.Equal(remote) || !explicit && !remote.HigherThan(local)
		if !local.Equal(semver.NewEmptySemVer()) && satisfied && variant == pkg.Variant {
			log.Subf("%s: up to date: %s (checked in %s)\n", pkg.Name(), local, time.Since(checkStarted).Round(time.Millisecond))

			if dry {
				return nil
			}

			return pkg.updatePath(true)
		}
	}

	log.Subf("%s: %s: %s (checked in %s)\n", pkg.Name(), label, remote, time.Since(checkStarted).Round(time.Millisecond))

	if dry {
		return nil
	}

	return installResolvedPackage(ctx, pkg, remote)
}

func (pkg *Package) installVersion(version semver.SemVer) error {
	log.Stepf("installing %s %s\n", pkg.Name(), version)

	installStarted := time.Now()

	err := pkg.Install(version)
	if err != nil {
		return err
	}

	err = pkg.ValidateBinary(pkg.Path, version)
	if err != nil {
		return err
	}

	err = pkg.RecordInstallation(version)
	if err != nil {
		return err
	}

	err = pkg.updatePath(true)
	if err != nil {
		return err
	}

	log.Successf("installed %s %s in %s\n", pkg.Name(), version, time.Since(installStarted).Round(time.Millisecond))

	return nil
}

func (pkg *Package) IsInstalled() (bool, error) {
	if pkg.Definition.Source == "msvc" {
		// A launcher may be missing or belong to another toolchain.
		_, err := os.Stat(filepath.Join(msvcRoot(pkg.Path), msvcVersionFile))
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}

		return err == nil, err
	}

	var installed bool

	for index := range len(pkg.Definition.Companions) + 1 {
		path := pkg.BinaryPath(index)

		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}

		if err != nil {
			return false, err
		}

		if !info.Mode().IsRegular() {
			return false, fmt.Errorf("%s is not a regular file", path)
		}

		installed = true
	}

	if !installed && pkg.hasInstallerRevision() {
		config, err := ReadConfig()
		if err != nil {
			return false, err
		}

		installed = config.Packages[pkg.Definition.Name].Release != ""
	}

	return installed, nil
}

func (pkg *Package) toolchainDir() string {
	switch pkg.Definition.Source {
	case "go", "rust":
		return filepath.Dir(filepath.Dir(pkg.Path))
	case "zig":
		return filepath.Dir(pkg.Path)
	}

	return ""
}

func (pkg *Package) Remove() error {
	installed, err := pkg.IsInstalled()
	if err != nil {
		return writeError(err)
	}

	// A failed recursive removal can leave a toolchain directory without its executable.
	toolchain := pkg.toolchainDir()
	if !installed && runtime.GOOS == "linux" && toolchain != "" {
		_, err = os.Stat(toolchain)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return writeError(err)
		}

		installed = err == nil
	}

	if !installed {
		err = pkg.RemoveInstallationRecord()
		if err != nil {
			return err
		}

		log.Infof("%s: not installed\n", pkg.Definition.Name)

		return pkg.updatePath(false)
	}

	err = pkg.checkPermissions(true)
	if err != nil {
		return err
	}

	log.Stepf("removing %s\n", pkg.Definition.Name)

	removeStarted := time.Now()

	switch {
	case pkg.Definition.Source == "go":
		err = RemoveGo()
	case pkg.Definition.Source == "msvc":
		err = removeMSVC(msvcRoot(pkg.Path))
	case toolchain != "":
		err = writeError(os.RemoveAll(toolchain))
	case pkg.Target.Installer == "msi":
		err = pkg.RemoveMSI()
	default:
		for index := range len(pkg.Definition.Companions) + 1 {
			err = os.Remove(pkg.BinaryPath(index))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return writeError(err)
			}
		}

		err = nil
	}

	if err != nil {
		return err
	}

	err = pkg.RemoveInstallationRecord()
	if err != nil {
		return err
	}

	err = pkg.updatePath(false)
	if err != nil {
		return err
	}

	log.Successf("removed %s in %s\n", pkg.Definition.Name, time.Since(removeStarted).Round(time.Millisecond))

	return nil
}

func (pkg *Package) Expand(value, version string) string {
	extension := ""

	if runtime.GOOS == "windows" {
		extension = ".exe"
	}

	tag := pkg.releaseTag(version)

	if pkg.hasInstallerRevision() {
		version, _, _ = strings.Cut(version, "-")
	}

	replacer := strings.NewReplacer("{name}", pkg.Definition.Name, "{binary}", pkg.Definition.Binary, "{version}", version, "{tag}", tag, "{os}", runtime.GOOS, "{arch}", runtime.GOARCH, "{ext}", extension, "{variant}", pkg.Variant)

	return replacer.Replace(value)
}

func (pkg *Package) BinaryPath(index int) string {
	if index == 0 {
		return pkg.Path
	}

	name := pkg.Definition.Companions[index-1]

	if runtime.GOOS == "windows" {
		name += ".exe"
	}

	return filepath.Join(filepath.Dir(pkg.Path), name)
}

func (pkg *Package) Name() string {
	if pkg.Variant == "" {
		return pkg.Definition.Name
	}

	return pkg.Definition.Name + ":" + pkg.Variant
}

func SelectPackages(names []string, allowTags bool) ([]*Package, error) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		return nil, fmt.Errorf("unsupported operating system: %s", runtime.GOOS)
	}

	if runtime.GOARCH != "amd64" {
		return nil, fmt.Errorf("unsupported architecture: %s", runtime.GOARCH)
	}

	packages := make([]*Package, 0, len(packageCatalog))
	selected := make(map[string]*Package, len(names))

	if len(names) == 0 {
		for index := range packageCatalog {
			definition := &packageCatalog[index]
			if _, supported := definition.Platforms[runtime.GOOS+"-"+runtime.GOARCH]; !supported {
				continue
			}

			pkg, err := ResolvePackage(definition, "")
			if err != nil {
				return nil, err
			}

			packages = append(packages, pkg)
		}

		return packages, nil
	}

	for _, name := range names {
		name = strings.TrimSpace(name)

		selector, tag, tagged := strings.Cut(name, "@")
		if tagged && !allowTags {
			return nil, fmt.Errorf("release tags are only supported by tap get: %q", name)
		}

		if tagged && (tag == "" || strings.Contains(tag, "@")) {
			return nil, fmt.Errorf("invalid package selector %q; expected package[:variant]@tag", name)
		}

		selector = strings.ToLower(selector)

		base, variant, explicit := strings.Cut(selector, ":")
		if base == "" || explicit && (variant == "" || strings.Contains(variant, ":")) {
			return nil, fmt.Errorf("invalid package selector %q; expected package or package:variant", name)
		}

		var definition *catalog.Package

		for index := range packageCatalog {
			if packageCatalog[index].Name == base {
				definition = &packageCatalog[index]

				break
			}
		}

		if definition == nil {
			return nil, fmt.Errorf("unknown package %q; use tap find to browse the catalog", name)
		}

		pkg, err := ResolvePackage(definition, variant)
		if err != nil {
			return nil, err
		}

		if tagged {
			pkg.RequestedVersion, err = pkg.parseRequestedTag(tag)
			if err != nil {
				return nil, fmt.Errorf("%s: invalid release tag %q: %w", pkg.Name(), tag, err)
			}
		}

		if previous, exists := selected[base]; exists {
			if previous.Variant != pkg.Variant {
				return nil, fmt.Errorf("conflicting variants for %s: %s and %s", base, previous.Variant, pkg.Variant)
			}

			if previous.RequestedVersion != pkg.RequestedVersion {
				return nil, fmt.Errorf("conflicting release selections for %s", base)
			}

			continue
		}

		selected[base] = pkg
		packages = append(packages, pkg)
	}

	return packages, nil
}

func ResolvePackage(definition *catalog.Package, variant string) (*Package, error) {
	target, supported := definition.Platforms[runtime.GOOS+"-"+runtime.GOARCH]
	if !supported {
		return nil, fmt.Errorf("%s does not support %s/%s", definition.Name, runtime.GOOS, runtime.GOARCH)
	}

	if variant == "" {
		variant = defaultPackageVariant(definition)
	}

	if variant != "" {
		selected, exists := definition.Variants[variant]
		if !exists {
			return nil, fmt.Errorf("unknown variant %q for %s; use tap info %s to see available variants", variant, definition.Name, definition.Name)
		}

		target, supported = selected.Platforms[runtime.GOOS+"-"+runtime.GOARCH]
		if !supported {
			return nil, fmt.Errorf("%s:%s does not support %s/%s", definition.Name, variant, runtime.GOOS, runtime.GOARCH)
		}
	}

	home, err := UserHomeDir()
	if err != nil {
		return nil, err
	}

	pkg := &Package{
		Definition: definition,
		Target:     target,
		Variant:    variant,
	}

	switch definition.Source {
	case "go":
		pkg.Path = GetGoBinaryPath()
	case "pace":
		pkg.Path = filepath.Join(filepath.Dir(GetGoBinaryPath()), pkg.Expand("{binary}{ext}", ""))
	case "msvc":
		pkg.Path = GetLocalBinaryPath("cl")
	case "rust":
		pkg.Path = GetRustBinaryPath(home)
	case "zig":
		pkg.Path = GetZigBinaryPath()
	default:
		path := pkg.Expand(target.Path, "")
		programFiles := os.Getenv("ProgramFiles")

		if strings.Contains(path, "{programfiles}") && !filepath.IsAbs(programFiles) {
			return nil, errors.New("programfiles must be absolute for msi installs")
		}

		replacer := strings.NewReplacer("{home}", home, "{bin}", filepath.Dir(GetLocalBinaryPath(definition.Binary)), "{programfiles}", programFiles)
		pkg.Path = filepath.Clean(filepath.FromSlash(replacer.Replace(path)))
	}

	if !filepath.IsAbs(pkg.Path) {
		return nil, fmt.Errorf("%s: could not resolve an absolute install path", definition.Name)
	}

	return pkg, nil
}

func missingGlibcLoader() bool {
	// Check the interpreter used by upstream glibc binaries rather than the distribution.
	_, err := os.Stat("/lib64/ld-linux-x86-64.so.2")

	return errors.Is(err, os.ErrNotExist)
}

func defaultPackageVariant(definition *catalog.Package) string {
	if runtime.GOOS != "linux" {
		return definition.DefaultVariant
	}

	if runtime.GOARCH == "amd64" && definition.DefaultVariant == "glibc" {
		musl := definition.Variants["musl"]
		if _, supported := musl.Platforms["linux-amd64"]; supported && missingGlibcLoader() {
			return "musl"
		}
	}

	if definition.Name != "rio" {
		return definition.DefaultVariant
	}

	session := os.Getenv("XDG_SESSION_TYPE")

	switch session {
	case "wayland":
		return "wayland"
	case "x11":
		return "x11"
	}

	if os.Getenv("WAYLAND_DISPLAY") != "" {
		return "wayland"
	}

	return definition.DefaultVariant
}
