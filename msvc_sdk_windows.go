package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var sdkCabinet = regexp.MustCompile(`(?i)[0-9a-f]{32}\.cab`)

func (files sdkFiles) components() []string {
	components := []string{
		"Windows SDK for Windows Store Apps Tools",
		"Windows SDK for Windows Store Apps Headers",
		"Windows SDK for Windows Store Apps Libs",
		"Universal CRT Headers Libraries and Sources",
		sdkDesktopLibs,
	}

	optional := []string{"Windows SDK for Windows Store Apps Headers OnecoreUap"}
	architectures := []string{"x86", "x64", "arm", "arm64"}

	for _, arch := range architectures {
		optional = append(optional, "Windows SDK OnecoreUap Headers "+arch, "Windows SDK Desktop Headers "+arch)
	}

	for _, name := range optional {
		if _, ok := files[strings.ToLower(name)+sdkMSISuffix]; ok {
			components = append(components, name)
		}
	}

	return components
}

// Only use locally selected filenames. MSI media references must also appear
// in the catalog's payload list with a SHA-256 digest.
func (files sdkFiles) download(stage, name string) error {
	file, ok := files[strings.ToLower(name)]
	if !ok {
		return fmt.Errorf("missing SDK payload %s", name)
	}

	out, err := os.Create(filepath.Join(stage, name))
	if err != nil {
		return err
	}

	err = downloadToFile(context.Background(), file.URL, file.SHA256, out, 0)
	if err != nil {
		out.Close()

		return fmt.Errorf("%s: %w", name, err)
	}

	return nil
}

func (files sdkFiles) extract(stage, root string) error {
	seen := make(map[string]bool)

	for _, component := range files.components() {
		name := component + sdkMSISuffix

		err := files.download(stage, name)
		if err != nil {
			return err
		}

		path := filepath.Join(stage, name)

		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		for _, match := range sdkCabinet.FindAll(data, -1) {
			cabinet := strings.ToLower(string(match))
			if seen[cabinet] {
				continue
			}

			err = files.download(stage, cabinet)
			if err != nil {
				return err
			}

			seen[cabinet] = true
		}

		err = RunMSI("/a", path, "TARGETDIR="+root)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}

		os.Remove(filepath.Join(root, name))
	}

	return nil
}
