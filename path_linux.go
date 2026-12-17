//go:build linux

package main

import (
	"path/filepath"
)

func (pkg *Package) updatePath(_ bool) error {
	return nil
}

func GetGoBinaryPath() string {
	return "/usr/local/go/bin/go"
}

func GetRustBinaryPath(_ string) string {
	return "/usr/local/rust/bin/rustc"
}

func GetZigBinaryPath() string {
	return "/usr/local/zig/zig"
}

func GetBunBinaryPath() string {
	home, err := UserHomeDir()
	if err != nil {
		return "bun"
	}

	return filepath.Join(home, ".bun", "bin", "bun")
}

func GetLocalBinaryPath(name string) string {
	return filepath.Join("/usr/local/bin", name)
}
