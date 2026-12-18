package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

const (
	maxVSCatalogSize = 64 << 20
	msvcToolsSuffix  = ".tools.hostx64.targetx64.base"
	sdkComponent     = "microsoft.visualstudio.component.windows11sdk."
	sdkDesktopLibs   = "Windows SDK Desktop Libs x64"
	sdkMSISuffix     = "-x86_en-us.msi"
)

type vsManifest struct {
	Info      vsManifestInfo
	Packages  []vsPackage
	Signature json.RawMessage
}

type vsSignature struct {
	SignInfo vsSignInfo
}

type vsSignInfo struct {
	DigestMethod string
	DigestValue  []byte
}

type vsPackage struct {
	ID           string
	Language     string
	Version      string
	Dependencies map[string]json.RawMessage
	Payloads     []vsPayload
}

type vsCatalog map[string]vsPackage

type sdkFiles map[string]vsPayload

// Component IDs include the toolset version, which differs from the VS release.
func (catalog vsCatalog) toolsetPrefix() string {
	var (
		prefix string
		minor  int
	)

	preview := catalog["microsoft.vc.preview.tools.hostx64.targetx64"].Version

	for name := range catalog {
		base, ok := strings.CutSuffix(name, msvcToolsSuffix)
		if !ok || strings.Contains(base, ".premium") {
			continue
		}

		version, ok := strings.CutPrefix(base, "microsoft.vc.14.")
		if !ok {
			continue
		}

		part, _, _ := strings.Cut(version, ".")
		if strings.HasPrefix(preview, "14."+part+".") {
			continue
		}

		number, err := strconv.Atoi(part)
		if err == nil && (number > minor || number == minor && base > prefix) {
			prefix = base
			minor = number
		}
	}

	return prefix
}

func (catalog vsCatalog) selectTools() (string, sdkFiles, error) {
	var (
		component string
		build     int
	)

	for name := range catalog {
		suffix, ok := strings.CutPrefix(name, sdkComponent)
		if !ok {
			continue
		}

		number, err := strconv.Atoi(suffix)
		if err == nil && number > build {
			component = name
			build = number
		}
	}

	prefix := catalog.toolsetPrefix()
	if prefix == "" || component == "" {
		return "", nil, errors.New("missing x64 MSVC toolset or Windows 11 SDK")
	}

	for dependency := range catalog[component].Dependencies {
		payloads := catalog[strings.ToLower(dependency)].Payloads
		files := make(sdkFiles, len(payloads))

		for _, payload := range payloads {
			path := strings.ReplaceAll(payload.FileName, `\`, "/")

			name, ok := strings.CutPrefix(strings.ToLower(path), "installers/")
			if ok {
				files[name] = payload
			}
		}

		if _, ok := files[strings.ToLower(sdkDesktopLibs+sdkMSISuffix)]; ok {
			return prefix, files, nil
		}
	}

	return "", nil, fmt.Errorf("no SDK payloads for %s", component)
}

func fetchVSCatalog(release vsRelease) (vsCatalog, error) {
	payload := release.Catalog
	if !strings.HasPrefix(payload.URL, "https://download.visualstudio.microsoft.com/download/") {
		return nil, errors.New("invalid VS 2022 catalog URL")
	}

	client := *downloadClient

	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}

	resp, err := client.Get(payload.URL)
	if err != nil {
		return nil, err
	}

	data, err := ReadResponse(resp, maxVSCatalogSize)
	if err != nil {
		return nil, err
	}

	return parseVSCatalog(data, release)
}

func parseVSCatalog(data []byte, release vsRelease) (vsCatalog, error) {
	payload := release.Catalog

	expected, err := parseSHA256(payload.SHA256)
	if err != nil {
		return nil, err
	}

	var manifest vsManifest

	err = json.Unmarshal(bytes.TrimPrefix(data, []byte(vsManifestBOM)), &manifest)
	if err != nil {
		return nil, err
	}

	if manifest.Info != release.Info {
		return nil, errors.New("VS 2022 catalog does not match the channel release")
	}

	// Microsoft also serves a smaller catalog at the channel's content-addressed URL.
	// For that form HTTPS authenticates the metadata; its embedded digest detects corruption.
	actual := sha256.Sum256(data)
	if !bytes.Equal(actual[:], expected) {
		compact := int64(len(data)) < payload.Size && strings.HasSuffix(payload.URL, "/"+payload.SHA256+"/VisualStudio.vsman")
		if !compact || !validVSCatalogDigest(data, manifest.Signature) {
			return nil, fmt.Errorf("sha256 mismatch: expected %x, got %x", expected, actual)
		}
	}

	catalog := make(vsCatalog, len(manifest.Packages))

	for index := range manifest.Packages {
		pkg := &manifest.Packages[index]
		if pkg.Language != "" && !strings.EqualFold(pkg.Language, "en-US") {
			continue
		}

		name := strings.ToLower(pkg.ID)

		if _, exists := catalog[name]; !exists {
			catalog[name] = *pkg
		}
	}

	return catalog, nil
}

func validVSCatalogDigest(data, raw []byte) bool {
	var signature vsSignature

	err := json.Unmarshal(raw, &signature)
	if err != nil || signature.SignInfo.DigestMethod != "sha256" {
		return false
	}

	// The digest covers the original bytes through the comma before the final signature member.
	body := bytes.TrimSuffix(bytes.TrimSpace(data), []byte("}"))

	before, ok := bytes.CutSuffix(bytes.TrimSpace(body), raw)
	if !ok {
		return false
	}

	key := bytes.TrimSuffix(bytes.TrimSpace(before), []byte(":"))

	prefix, ok := bytes.CutSuffix(bytes.TrimSpace(key), []byte(`"signature"`))
	if !ok {
		return false
	}

	digest := sha256.Sum256(bytes.TrimRight(prefix, " \t\r\n"))

	return bytes.Equal(digest[:], signature.SignInfo.DigestValue)
}
