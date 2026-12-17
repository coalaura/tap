package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/coalaura/semver"
)

const (
	RustDistURL      = "https://static.rust-lang.org/dist/"
	RustXZDictionary = 128 << 20
)

func (pkg *Package) installRust(version semver.SemVer) error {
	destination := pkg.toolchainDir()

	directory, err := os.MkdirTemp(filepath.Dir(destination), ".tap-rust-*")
	if err != nil {
		return writeError(err)
	}

	defer os.RemoveAll(directory)

	payload := filepath.Join(directory, "rust")

	err = os.Mkdir(payload, 0755)
	if err != nil {
		return err
	}

	target := RustPlatform()
	components := [...]string{"rustc", "rust-std", "cargo"}

	for _, component := range components {
		err = installRustComponent(payload, component, target, version)
		if err != nil {
			return fmt.Errorf("%s: %w", component, err)
		}
	}

	// The component manifests belong to upstream's installer, not the sysroot.
	err = os.Remove(filepath.Join(payload, "manifest.in"))
	if err != nil {
		return err
	}

	bin := filepath.Join(payload, "bin")

	err = pkg.ValidateBinary(filepath.Join(bin, filepath.Base(pkg.Path)), version)
	if err != nil {
		return err
	}

	// Cargo's patch version can differ from rustc's.
	_, err = ResolveBinaryVersion(filepath.Join(bin, filepath.Base(pkg.BinaryPath(1))), pkg.Definition.Args)
	if err != nil {
		return err
	}

	err = validateRustStd(payload, target)
	if err != nil {
		return err
	}

	return ReplaceDirectory(payload, destination)
}

func FetchLatestRustVersion() (semver.SemVer, error) {
	body, err := fetchRustMetadata("channel-rust-stable.toml")
	if err != nil {
		return semver.Invalid, err
	}

	// Other packages in the channel manifest have independent versions.
	inRust := false

	for line := range bytes.Lines(body) {
		line = bytes.TrimSpace(line)
		if bytes.HasPrefix(line, []byte("[")) {
			inRust = bytes.Equal(line, []byte("[pkg.rust]"))

			continue
		}

		if !inRust {
			continue
		}

		key, value, found := bytes.Cut(line, []byte("="))
		if found && bytes.Equal(bytes.TrimSpace(key), []byte("version")) {
			version, _, _ := strings.Cut(strings.Trim(string(value), " \t\""), " ")

			return ParseVersionTag(version, "")
		}
	}

	return semver.Invalid, errors.New("no stable rust version found")
}

func fetchRustMetadata(name string) ([]byte, error) {
	response, err := metadataClient.Get(RustDistURL + name)
	if err != nil {
		return nil, err
	}

	return ReadResponse(response, MaxMetadataSize)
}

func installRustComponent(payload, component, target string, version semver.SemVer) error {
	base := component + "-" + version.String() + "-" + target
	name := base + ".tar.xz"

	body, err := fetchRustMetadata(name + ".sha256")
	if err != nil {
		return err
	}

	digest, err := parseChecksumFile(body, name)
	if err != nil {
		return err
	}

	archive, err := DownloadTempFile(RustDistURL+name, ".tar.xz", digest)
	if err != nil {
		return err
	}

	defer os.Remove(archive)

	if component == "rust-std" {
		component += "-" + target
	}

	log.Subf("rust: extracting %s\n", component)

	return extractTarXzSubdir(archive, payload, base+"/"+component+"/", RustXZDictionary)
}

func validateRustStd(payload, target string) error {
	libraries, err := os.ReadDir(filepath.Join(payload, "lib", "rustlib", target, "lib"))
	if err != nil {
		return err
	}

	for _, library := range libraries {
		name := library.Name()
		if strings.HasPrefix(name, "libstd-") && strings.HasSuffix(name, ".rlib") {
			return nil
		}
	}

	return errors.New("rust standard library not found")
}
