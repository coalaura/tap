package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/coalaura/semver"
)

const msvcCheckSource = "#include <windows.h>\n#include <vector>\nint main() { return GetCurrentProcessId() == 0; }\n"

func (catalog vsCatalog) toolPackages(prefix string) []string {
	packages := []string{
		"microsoft.visualcpp.dia.sdk",
		prefix + msvcToolsSuffix,
		prefix + ".tools.hostx64.targetx64.res.base",
		prefix + ".crt.headers.base",
		prefix + ".crt.x64.desktop.base",
	}

	optional := []string{
		".crt.source.base",
		".crt.x64.store.base",
		".asan.headers.base",
		".asan.x64.base",
		".pgo.headers.base",
		".pgo.x64.base",
		".premium.tools.hostx64.targetx64.base",
	}

	for _, suffix := range optional {
		if _, ok := catalog[prefix+suffix]; ok {
			packages = append(packages, prefix+suffix)
		}
	}

	redist := prefix + ".crt.redist.x64.base"
	if _, ok := catalog[redist]; !ok {
		for dependency := range catalog["microsoft.visualcpp.crt.redist.x64"].Dependencies {
			name := strings.ToLower(dependency)
			if strings.HasSuffix(name, ".base") {
				redist = name

				break
			}
		}
	}

	if _, ok := catalog[redist]; ok {
		packages = append(packages, redist)
	}

	return packages
}

func (catalog vsCatalog) extractMSVC(prefix, stage string) error {
	for _, name := range catalog.toolPackages(prefix) {
		files := catalog[name].Payloads
		if len(files) == 0 {
			return fmt.Errorf("missing VS package %s", name)
		}

		for _, file := range files {
			err := file.extractVSIX(stage)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}

	return nil
}

func (file vsPayload) extractVSIX(stage string) error {
	path, err := DownloadTempFile(file.URL, ".vsix", file.SHA256)
	if err != nil {
		return err
	}

	defer os.Remove(path)

	return ExtractZipFile(path, stage)
}

func installMSVC(dst string, version semver.SemVer) error {
	err := checkMSVCDirectory(dst)
	if err != nil {
		return err
	}

	_, err = msvcLaunchers(dst, true)
	if err != nil {
		return err
	}

	release, err := fetchMSVCChannel()
	if err != nil {
		return err
	}

	if !release.Version.Equal(version) {
		return errors.New("VS 2022 channel changed during installation, retry the update")
	}

	if !acceptMSVCLicense(release.License) {
		return errors.New("the Microsoft license terms were not accepted")
	}

	catalog, err := fetchVSCatalog(release.Catalog)
	if err != nil {
		return err
	}

	prefix, sdk, err := catalog.selectTools()
	if err != nil {
		return err
	}

	err = os.MkdirAll(filepath.Dir(dst), 0755)
	if err != nil {
		return writeError(err)
	}

	stage, err := os.MkdirTemp(filepath.Dir(dst), ".tap-msvc-*")
	if err != nil {
		return err
	}

	defer os.RemoveAll(stage)

	err = catalog.extractMSVC(prefix, stage)
	if err != nil {
		return err
	}

	root := filepath.Join(stage, "msvc")

	err = os.Rename(filepath.Join(stage, "Contents"), root)
	if err != nil {
		return err
	}

	err = sdk.extract(stage, root)
	if err != nil {
		return err
	}

	err = prepareMSVC(root)
	if err != nil {
		return err
	}

	err = checkMSVC(stage, root)
	if err != nil {
		return err
	}

	err = os.WriteFile(filepath.Join(root, msvcVersionFile), []byte(version.String()+"\n"), 0644)
	if err != nil {
		return err
	}

	err = publishMSVC(root, dst)
	if err != nil {
		return err
	}

	log.Subf("msvc: compiler and SDK commands installed in %s\n", filepath.Dir(dst))

	return nil
}

func acceptMSVCLicense(license string) bool {
	if os.Getenv("TAP_ACCEPT_MSVC_LICENSE") == "1" {
		return true
	}

	fmt.Fprintf(os.Stderr, "Accept Microsoft Build Tools terms (%s)? [y/N] ", license)
	input := bufio.NewScanner(os.Stdin)

	return input.Scan() && strings.EqualFold(strings.TrimSpace(input.Text()), "y")
}

func fetchVSCatalog(payload vsPayload) (vsCatalog, error) {
	path, err := DownloadTempFile(payload.URL, ".vsman", payload.SHA256)
	if err != nil {
		return nil, err
	}

	defer os.Remove(path)

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	return parseVSCatalog(data)
}

func prepareMSVC(root string) error {
	env, err := resolveMSVCEnvironment(root)
	if err != nil {
		return err
	}

	for _, name := range msvcTools {
		path := env.tool(name)

		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("missing required tool %s", path)
		}
	}

	dia := filepath.Join(root, "DIA%20SDK", "bin", "amd64", "msdia140.dll")

	err = CopyFile(dia, filepath.Join(env.compiler, "msdia140.dll"))
	if err != nil {
		return err
	}

	err = copyDebugCRT(root, env.compiler)
	if err != nil {
		return err
	}

	executable, err := os.Executable()
	if err != nil {
		return err
	}

	return CopyFile(executable, filepath.Join(root, msvcLauncher))
}

// Make debug CRT DLLs available to programs launched from the developer shell.
func copyDebugCRT(root, bin string) error {
	redist := filepath.Join(root, "VC", "Redist", "MSVC")

	versions, err := os.ReadDir(redist)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		return err
	}

	for _, version := range versions {
		debug := filepath.Join(redist, version.Name(), "debug_nonredist", "x64")

		err = filepath.WalkDir(debug, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}

			if !entry.IsDir() && strings.EqualFold(filepath.Ext(path), ".dll") {
				return CopyFile(path, filepath.Join(bin, entry.Name()))
			}

			return nil
		})

		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	return nil
}

// Exercise the staged headers, compiler, Windows import libraries and linker.
func checkMSVC(stage, root string) error {
	compiler := filepath.Join(stage, "cl.exe")

	err := os.Link(filepath.Join(root, msvcLauncher), compiler)
	if err != nil {
		return err
	}

	err = os.WriteFile(filepath.Join(stage, "check.cpp"), []byte(msvcCheckSource), 0644)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), VersionCommandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, compiler, "/nologo", "/EHsc", "check.cpp", "kernel32.lib")
	cmd.Dir = stage

	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("MSVC smoke test: %w: %s", err, output)
	}

	return nil
}
