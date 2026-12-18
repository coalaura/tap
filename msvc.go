package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/coalaura/semver"
)

const (
	msvcLauncher    = ".tap-launcher.exe"
	msvcVersionFile = ".tap-version"
	vsManifestBOM   = "\xef\xbb\xbf"
)

type vsRelease struct {
	Version semver.SemVer
	Info    vsManifestInfo
	Catalog vsPayload
	License string
}

type vsPayload struct {
	FileName string
	URL      string
	SHA256   string
	Size     int64
}

type vsChannel struct {
	Info         vsManifestInfo
	ChannelItems []vsChannelItem
}

type vsManifestInfo struct {
	BuildVersion          string
	ProductDisplayVersion string
}

type vsChannelItem struct {
	ID                 string
	Payloads           []vsPayload
	LocalizedResources []vsResource
}

type vsResource struct {
	Language string
	License  string
}

// Track the channel release so SDK-only servicing updates also trigger a refresh.
func fetchMSVCChannel() (vsRelease, error) {
	resp, err := metadataClient.Get("https://aka.ms/vs/17/release/channel")
	if err != nil {
		return vsRelease{Version: semver.Invalid}, err
	}

	body, err := ReadResponse(resp, MaxMetadataSize)
	if err != nil {
		return vsRelease{Version: semver.Invalid}, err
	}

	return parseMSVCChannel(body)
}

func parseMSVCChannel(body []byte) (vsRelease, error) {
	var channel vsChannel

	release := vsRelease{Version: semver.Invalid}

	err := json.Unmarshal(bytes.TrimPrefix(body, []byte(vsManifestBOM)), &channel)
	if err != nil {
		return release, err
	}

	for _, item := range channel.ChannelItems {
		switch item.ID {
		case "Microsoft.VisualStudio.Manifests.VisualStudio":
			if len(item.Payloads) > 0 {
				release.Catalog = item.Payloads[0]
			}
		case "Microsoft.VisualStudio.Product.BuildTools":
			for _, resource := range item.LocalizedResources {
				if strings.EqualFold(resource.Language, "en-US") {
					release.License = resource.License
				}
			}
		}
	}

	if channel.Info.BuildVersion == "" || release.Catalog.URL == "" || release.License == "" {
		return release, errors.New("missing VS 2022 build, catalog or Build Tools license")
	}

	release.Info = channel.Info
	release.Version, err = semver.ParseSemVer(channel.Info.ProductDisplayVersion, false)

	return release, err
}

func msvcRoot(launcher string) string {
	return filepath.Join(filepath.Dir(launcher), "msvc")
}

func installedMSVCVersion(dir string) (semver.SemVer, error) {
	data, err := os.ReadFile(filepath.Join(dir, msvcVersionFile))
	if err != nil {
		return semver.Invalid, err
	}

	return semver.ParseSemVer(strings.TrimSpace(string(data)), false)
}

// Never replace or recursively remove an unrelated directory.
func checkMSVCDirectory(dir string) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		return err
	}

	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("expected a toolchain directory at %s", dir)
	}

	_, err = installedMSVCVersion(dir)
	if err != nil {
		return fmt.Errorf("refusing to modify unmanaged directory %s: %w", dir, err)
	}

	return nil
}

func removeMSVC(dir string) error {
	err := checkMSVCDirectory(dir)
	if err != nil {
		return err
	}

	err = removeMSVCLaunchers(dir)
	if err != nil {
		return writeError(err)
	}

	return writeError(os.RemoveAll(dir))
}
