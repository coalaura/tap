package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type msvcEnvironment struct {
	compiler  string
	utilities string
	variables []string
}

var msvcTools = []string{"cl.exe", "link.exe", "lib.exe", "dumpbin.exe", "nmake.exe", "ml64.exe", "rc.exe", "mt.exe"}

func (env msvcEnvironment) tool(name string) string {
	if name == "rc.exe" || name == "mt.exe" {
		return filepath.Join(env.utilities, name)
	}

	return filepath.Join(env.compiler, name)
}

// Hard links let build systems invoke real .exe files without a shell. Keep a
// private link in the toolchain so removal can distinguish ours from other tools.
func msvcLaunchers(root string, strict bool) ([]string, error) {
	anchor, err := os.Lstat(filepath.Join(root, msvcLauncher))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	if anchor != nil && !anchor.Mode().IsRegular() {
		return nil, fmt.Errorf("invalid MSVC launcher in %s", root)
	}

	paths := make([]string, 0, len(msvcTools))

	for _, name := range msvcTools {
		path := filepath.Join(filepath.Dir(root), name)

		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}

		if err != nil {
			return nil, err
		}

		if anchor != nil && info.Mode().IsRegular() && os.SameFile(anchor, info) {
			paths = append(paths, path)
		} else if strict {
			return nil, fmt.Errorf("refusing to overwrite unmanaged tool %s", path)
		}
	}

	return paths, nil
}

func removeMSVCLaunchers(root string) error {
	paths, err := msvcLaunchers(root, false)
	if err != nil {
		return err
	}

	for _, path := range paths {
		err = os.Remove(path)
		if err != nil {
			return err
		}
	}

	return nil
}

func publishMSVC(root, dst string) error {
	err := checkMSVCDirectory(dst)
	if err != nil {
		return err
	}

	previous, err := msvcLaunchers(dst, true)
	if err != nil {
		return err
	}

	// Restore the old links if publishing fails before the directory swap.
	removed := 0
	installed := make([]string, 0, len(msvcTools))

	defer func() {
		_, err := os.Stat(root)
		if errors.Is(err, os.ErrNotExist) {
			return
		}

		for _, path := range installed {
			os.Remove(path)
		}

		for _, path := range previous[:removed] {
			os.Link(filepath.Join(dst, msvcLauncher), path)
		}
	}()

	for _, path := range previous {
		err = os.Remove(path)
		if err != nil {
			return err
		}

		removed++
	}

	for _, name := range msvcTools {
		path := filepath.Join(filepath.Dir(dst), name)

		err = os.Link(filepath.Join(root, msvcLauncher), path)
		if err != nil {
			return err
		}

		installed = append(installed, path)
	}

	return ReplaceDirectory(root, dst)
}

func runMSVCLauncher() {
	path, err := os.Executable()
	if err != nil {
		return
	}

	name := strings.ToLower(filepath.Base(path))
	if !slices.Contains(msvcTools, name) {
		return
	}

	env, err := resolveMSVCEnvironment(msvcRoot(path))
	if err == nil {
		command := exec.Command(env.tool(name), os.Args[1:]...)
		command.Env = env.variables
		command.Stdin = os.Stdin
		command.Stdout = os.Stdout
		command.Stderr = os.Stderr

		err = command.Run()
	}

	if err == nil {
		os.Exit(0)
	}

	exit, ok := errors.AsType[*exec.ExitError](err)
	if ok {
		os.Exit(exit.ExitCode())
	}

	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func resolveMSVCEnvironment(root string) (msvcEnvironment, error) {
	toolset, err := msvcDirectory(root, "VC/Tools/MSVC")
	if err != nil {
		return msvcEnvironment{}, err
	}

	sdk, err := msvcDirectory(root, "Windows Kits/10/Include")
	if err != nil {
		return msvcEnvironment{}, err
	}

	tools := filepath.Join(root, "VC", "Tools", "MSVC", toolset)
	kits := filepath.Join(root, "Windows Kits", "10")
	compiler := filepath.Join(tools, "bin", "Hostx64", "x64")
	utilities := filepath.Join(kits, "bin", sdk, "x64")
	include := filepath.Join(kits, "Include", sdk)
	libraries := filepath.Join(kits, "Lib", sdk)

	variables := append(os.Environ(),
		"VSCMD_ARG_HOST_ARCH=x64",
		"VSCMD_ARG_TGT_ARCH=x64",
		"VCToolsVersion="+toolset,
		"VCToolsInstallDir="+tools+`\`,
		"WindowsSdkDir="+kits+`\`,
		"WindowsSDKVersion="+sdk+`\`,
		"UCRTVersion="+sdk,
		"UniversalCRTSdkDir="+kits+`\`,
		"PATH="+compiler+";"+utilities+";"+os.Getenv("PATH"),
		"INCLUDE="+tools+`\include;`+include+`\ucrt;`+include+`\shared;`+include+`\um;`+include+`\winrt;`+include+`\cppwinrt`,
		"LIB="+tools+`\lib\x64;`+libraries+`\ucrt\x64;`+libraries+`\um\x64`,
	)

	return msvcEnvironment{
		compiler:  compiler,
		utilities: utilities,
		variables: variables,
	}, nil
}

func msvcDirectory(root, name string) (string, error) {
	entries, err := os.ReadDir(filepath.Join(root, name))
	if err != nil {
		return "", err
	}

	if len(entries) != 1 || !entries[0].IsDir() || strings.Trim(entries[0].Name(), "0123456789.") != "" {
		return "", fmt.Errorf("expected one version directory in %s", name)
	}

	return entries[0].Name(), nil
}
