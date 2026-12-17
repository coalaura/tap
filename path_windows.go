//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func GetGoBinaryPath() string {
	return filepath.Join(os.Getenv("ProgramFiles"), "Go", "bin", "go.exe")
}

func GetRustBinaryPath(home string) string {
	return filepath.Join(home, ".rust", "bin", "rustc.exe")
}

func GetZigBinaryPath() string {
	home, err := UserHomeDir()
	if err != nil {
		return "zig.exe"
	}

	return filepath.Join(home, ".zig", "zig.exe")
}

func GetLocalBinaryPath(name string) string {
	home, err := UserHomeDir()
	if err != nil {
		return name + ".exe"
	}

	return filepath.Join(home, ".bin", name+".exe")
}

func GetBunBinaryPath() string {
	home, err := UserHomeDir()
	if err != nil {
		return "bun.exe"
	}

	return filepath.Join(home, ".bun", "bin", "bun.exe")
}

func removePathEntry(path, entry string) string {
	// Remove only the literal entry we added. Preserve quoting and variable references elsewhere.
	var (
		start  int
		quotes int
	)

	for part := range strings.SplitSeq(path, ";") {
		if quotes%2 == 0 && part == entry {
			rest := path[start+len(part):]

			if start > 0 {
				return path[:start-1] + rest
			}

			return strings.TrimPrefix(rest, ";")
		}

		quotes += strings.Count(part, `"`)
		start += len(part) + 1
	}

	return path
}

func hasCommands(directory string) (bool, error) {
	files, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	for _, file := range files {
		if file.IsDir() {
			continue
		}

		switch strings.ToLower(filepath.Ext(file.Name())) {
		case ".exe", ".com", ".bat", ".cmd", ".ps1":
			return true, nil
		}
	}

	return false, nil
}
