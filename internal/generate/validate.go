package main

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/coalaura/tap/internal/catalog"
)

func validatePackage(definition *catalog.Package) error {
	if !validName(definition.Name) || !validName(definition.Binary) {
		return errors.New("name and binary must contain only lowercase letters, digits, hyphens, underscores or dots, and start with a letter or digit")
	}

	if strings.TrimSpace(definition.Description) == "" {
		return errors.New("description is required")
	}

	switch definition.Source {
	case "github", "pace":
		owner, repository, ok := strings.Cut(definition.Repository, "/")
		if !ok || !validRepositoryPart(owner) || !validRepositoryPart(repository) {
			return errors.New("repository must be owner/name")
		}

		if definition.Source == "pace" && definition.Binary != "pace" {
			return errors.New("pace requires the matching binary name")
		}
	case "go", "msvc", "zig":
		if definition.Binary != definition.Source {
			return fmt.Errorf("%s requires the matching binary name", definition.Source)
		}
	case "rust":
		if definition.Binary != "rustc" || len(definition.Companions) != 1 || definition.Companions[0] != "cargo" {
			return errors.New("rust requires rustc with cargo as its companion")
		}
	default:
		return fmt.Errorf("unknown source %q (expected github, go, msvc, pace, rust or zig)", definition.Source)
	}

	if len(definition.Companions) != 0 && definition.Source != "github" && definition.Source != "pace" && definition.Source != "rust" {
		return errors.New("companions require the github, pace or rust source")
	}

	if definition.Source == "pace" {
		hasCompilers := slices.Contains(definition.Companions, "compilepe") && slices.Contains(definition.Companions, "asmpe")
		if len(definition.Companions) != 2 || !hasCompilers {
			return errors.New("pace requires compilepe and asmpe as companions")
		}
	}

	commands := make(map[string]struct{}, len(definition.Companions)+1)
	commands[definition.Binary] = struct{}{}

	for _, companion := range definition.Companions {
		if !validName(companion) {
			return fmt.Errorf("invalid companion binary %q", companion)
		}

		if _, exists := commands[companion]; exists {
			return fmt.Errorf("duplicate binary %q", companion)
		}

		commands[companion] = struct{}{}
	}

	if definition.Checksums != "" {
		if definition.Source != "github" && definition.Source != "pace" {
			return errors.New("checksums require the github or pace source")
		}

		err := validateTemplate(definition.Checksums, false)
		if err != nil {
			return fmt.Errorf("checksums: %w", err)
		}

		if strings.ContainsAny(definition.Checksums, "/\\") {
			return errors.New("checksums must be a filename")
		}
	}

	if len(definition.Platforms) == 0 {
		return errors.New("at least one platform is required")
	}

	for platform, target := range definition.Platforms {
		if platform != "windows-amd64" && platform != "linux-amd64" {
			return fmt.Errorf("unsupported platform %q", platform)
		}

		err := validateTarget(definition, platform, &target)
		if err != nil {
			return fmt.Errorf("%s: %w", platform, err)
		}

		definition.Platforms[platform] = target
	}

	return validateVariants(definition)
}

func validateVariants(definition *catalog.Package) error {
	if len(definition.Variants) == 0 {
		if definition.Variants != nil {
			return errors.New("variants must contain at least one variant")
		}

		if definition.DefaultVariant != "" {
			return errors.New("default_variant requires variants")
		}

		if strings.Contains(definition.Asset, "{variant}") || strings.Contains(definition.Checksums, "{variant}") {
			return errors.New("{variant} requires variants")
		}

		for _, target := range definition.Platforms {
			if strings.Contains(target.Asset, "{variant}") || strings.Contains(target.Executable, "{variant}") {
				return errors.New("{variant} requires variants")
			}
		}

		return nil
	}

	if definition.Source != "github" {
		return errors.New("variants require the github source")
	}

	if _, exists := definition.Variants[definition.DefaultVariant]; !exists {
		return errors.New("default_variant must name a defined variant")
	}

	for name, variant := range definition.Variants {
		if !validName(name) {
			return fmt.Errorf("invalid variant name %q", name)
		}

		if variant.Asset != "" {
			err := validateTemplate(variant.Asset, false)
			if err != nil || strings.ContainsAny(variant.Asset, "/\\") {
				return fmt.Errorf("variant %s: invalid asset template", name)
			}
		}

		for platform, target := range variant.Platforms {
			if _, supported := definition.Platforms[platform]; !supported {
				return fmt.Errorf("variant %s: unsupported platform %q", name, platform)
			}

			if target.Path != "" {
				return fmt.Errorf("variant %s: install paths must be shared with the package", name)
			}

			if target.Installer != "" {
				return fmt.Errorf("variant %s: installers must be shared with the package", name)
			}

			if target.Repository != "" || target.Tag != "" {
				return fmt.Errorf("variant %s: release sources must be shared with the package", name)
			}
		}

		targets := make(map[string]catalog.Target, len(definition.Platforms))

		for platform, base := range definition.Platforms {
			if variant.Asset != "" {
				base.Asset = variant.Asset
			}

			override := variant.Platforms[platform]
			if override.Asset != "" {
				base.Asset = override.Asset
			}

			if override.Executable != "" {
				base.Executable = override.Executable
			}

			err := validateTarget(definition, platform, &base)
			if err != nil {
				return fmt.Errorf("variant %s %s: %w", name, platform, err)
			}

			targets[platform] = base
		}

		variant.Platforms = targets

		definition.Variants[name] = variant
	}

	return nil
}

func validateTarget(definition *catalog.Package, platform string, target *catalog.Target) error {
	if target.Repository != "" || target.Tag != "" {
		if definition.Source != "github" {
			return errors.New("platform release overrides require the github source")
		}
	}

	if target.Repository != "" {
		owner, repository, ok := strings.Cut(target.Repository, "/")
		if !ok || !validRepositoryPart(owner) || !validRepositoryPart(repository) {
			return errors.New("repository must be owner/name")
		}
	}

	if target.Tag != "" {
		prefix, suffix, found := strings.Cut(target.Tag, "{version}")
		if !found || strings.ContainsAny(prefix, "{}") || suffix != "" && suffix != "-{revision}" {
			return errors.New("tag must be a prefix followed by {version} and optionally -{revision}")
		}

		if suffix != "" && target.Installer != "msi" {
			return errors.New("installer revisions require the msi installer")
		}
	}

	switch target.Installer {
	case "":
	case "msi":
		if definition.Source != "github" || platform != "windows-amd64" {
			return errors.New("msi requires the github source and windows-amd64")
		}

		if len(definition.Companions) != 0 {
			return errors.New("msi does not support companions")
		}
	default:
		return fmt.Errorf("unknown installer %q (expected msi or empty)", target.Installer)
	}

	if strings.Contains(target.Path, "{programfiles}") && target.Installer != "msi" {
		return errors.New("{programfiles} requires a Windows MSI installer")
	}

	if definition.Source == "pace" && target.Path != "" {
		return errors.New("pace uses the Go bin directory as its fixed install location")
	}

	if definition.Source == "msvc" && platform != "windows-amd64" {
		return errors.New("msvc requires windows-amd64")
	}

	switch definition.Source {
	case "go", "msvc", "rust", "zig":
		if target.Asset != "" || target.Executable != "" || target.Path != "" {
			return fmt.Errorf("%s uses official downloads and a fixed install location", definition.Source)
		}

		return nil
	}

	if target.Asset == "" {
		target.Asset = definition.Asset
	}

	if target.Installer == "msi" {
		if !strings.HasSuffix(target.Asset, ".msi") || target.Executable != "" || target.Path == "" {
			return errors.New("msi requires an .msi asset, an explicit install path and no archive executable")
		}
	} else if strings.HasSuffix(target.Asset, ".msi") {
		return errors.New(".msi assets require the msi installer")
	}

	if target.Path == "" && definition.Source != "pace" {
		target.Path = "{bin}/{binary}{ext}"
	}

	err := validateTemplate(target.Asset, false)
	if err != nil {
		return fmt.Errorf("asset: %w", err)
	}

	if target.Asset == "" || strings.ContainsAny(target.Asset, "/\\") {
		return errors.New("asset must be a filename")
	}

	err = validateTemplate(target.Executable, false)
	if err != nil {
		return fmt.Errorf("executable: %w", err)
	}

	if target.Executable != "" && !validRelativePath(target.Executable) {
		return errors.New("executable must be a relative archive path using forward slashes")
	}

	err = validateTemplate(target.Path, true)
	if err != nil {
		return fmt.Errorf("path: %w", err)
	}

	if definition.Source == "pace" {
		return nil
	}

	programFilesPath := target.Installer == "msi" && strings.HasPrefix(target.Path, "{programfiles}/")
	if !strings.HasPrefix(target.Path, "{bin}/") && !strings.HasPrefix(target.Path, "{home}/") && !programFilesPath {
		return errors.New("path must start with {bin}/ or {home}/, or {programfiles}/ for MSI installers")
	}

	if !validRelativePath(target.Path) {
		return errors.New("path must use forward slashes without parent traversal")
	}

	return nil
}

func validateTemplate(value string, installPath bool) error {
	for value != "" {
		before, after, found := strings.Cut(value, "{")
		if strings.Contains(before, "}") {
			return errors.New("unmatched template brace")
		}

		if !found {
			return nil
		}

		variable, remaining, closed := strings.Cut(after, "}")
		if !closed {
			return errors.New("unmatched template brace")
		}

		switch variable {
		case "name", "binary", "os", "arch", "ext":
		case "version", "tag", "variant":
			if installPath {
				return errors.New("install paths cannot depend on a version or variant")
			}
		case "bin", "home", "programfiles":
			if !installPath {
				return fmt.Errorf("{%s} is only valid in install paths", variable)
			}
		default:
			return fmt.Errorf("unknown template variable {%s}", variable)
		}

		value = remaining
	}

	return nil
}

func validName(value string) bool {
	if value == "" || value[0] == '-' || value[0] == '_' || value[0] == '.' {
		return false
	}

	for _, character := range value {
		if character >= 'a' && character <= 'z' || character >= '0' && character <= '9' || character == '-' || character == '_' || character == '.' {
			continue
		}

		return false
	}

	return true
}

func validRepositoryPart(value string) bool {
	return validName(strings.ToLower(value))
}

func validRelativePath(value string) bool {
	if strings.ContainsAny(value, "\\:\x00") || path.IsAbs(value) || path.Clean(value) != value || value == "." {
		return false
	}

	for component := range strings.SplitSeq(value, "/") {
		if component == ".." {
			return false
		}
	}

	return true
}
