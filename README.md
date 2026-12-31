<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/banner.svg">
  <source media="(prefers-color-scheme: light)" srcset=".github/banner-light.svg">
  <img alt="tap - a maple tree tapped for packages, with a parcel falling from its spout" src=".github/banner-light.svg">
</picture>

A small package manager for Windows and Linux (amd64). Installs and updates tools from a [built-in catalog](packages/), using their upstream releases.

## Install

### Linux

```sh
curl -fsSL https://src.ws2.sh/tap/install.sh | sh
```

- Installs to `/usr/local/bin/tap`, using `sudo` when not running as root.
- Requires `curl` and standard coreutils, including `sha256sum`.
- Prints PATH setup instructions if `/usr/local/bin` is missing from your PATH.

### Windows

```powershell
irm https://src.ws2.sh/tap/install.ps1 | iex
```

- Installs to `%USERPROFILE%\.bin\tap.exe` and adds that directory to your user and current PowerShell session PATH.
- Requires PowerShell 5.1 or newer. No administrator privileges needed to install Tap.

Both scripts download the latest stable [GitHub release](https://github.com/coalaura/tap/releases/latest) and verify it against the release's `SHA256SUMS`.

## Usage

```sh
tap find                # browse the catalog
tap find compiler       # search names and descriptions
tap get go zig bun      # install or update packages
tap get --dry go bun    # check for updates without installing
tap up                  # preview updates for installed packages and confirm
tap up --dry            # show the update plan without installing
tap up --yes            # update installed packages without confirmation
tap info go bun         # show details, installed versions and latest versions
tap ls                  # list installed catalog packages
tap rm bun              # remove a package
tap tap                 # update tap itself
```

`get`, `rm` and `info` accept multiple package names. Names are case-insensitive. Run `tap --help` for help or `tap --version` for Tap's version.

`get` defaults to the latest stable release and leaves an equal or newer installation of the selected variant alone. `ls` and `find` work offline; untagged `get`, `up`, `info` and `tap tap` check remote releases.

To select a specific release, use `tap get opencode@v1.19.6` or `tap get opencode:glibc@v1.19.6`. Tags are case-sensitive and must match the package's upstream version-tag format, such as `bun@bun-v1.3.0`, `go@go1.27.2` or `zig@0.15.2`. An explicit tag allows downgrades and works with `--dry` and `--force`; it does not pin future `get` or `up` operations.

`up` checks installed catalog packages, preserves their variants, and shows current and target versions before asking for confirmation (default: no). Use `--dry` to preview or `--yes` (`-y`) to skip confirmation. Failed checks and unknown variants are reported and skipped; independent updates can proceed, but any failure produces a nonzero exit status. Go updates are ordered before PACE, with required PACE reinstalls included in the plan; incompatible Go/PACE updates are skipped. Elevation is requested only after confirmation. Tap itself is updated separately with `tap tap`.

### Reinstalling and switching variants

```sh
tap get --force bun       # reinstall the latest stable release
tap get --dry --force bun # preview a forced reinstall
tap get onino             # use the default CPU variant
tap get onino:gpu         # install or switch to the GPU variant
```

- `--force` skips the installed-version check and can replace a newer version with the latest stable release.
- Variants share an install path; switching variants replaces the installed one.
- On Linux, packages with a `glibc` default and a `musl` alternative automatically use musl when the glibc loader `/lib64/ld-linux-x86-64.so.2` is missing. Use `package:glibc` or `package:musl` to select explicitly.
- Installed variants are recorded in `~/.config/tap.yml` on both platforms.

## Install locations

| Package | Windows | Linux |
| --- | --- | --- |
| Go | `%ProgramFiles%\Go` (official MSI) | `/usr/local/go` |
| MSVC | `%USERPROFILE%\.bin\msvc` | Not supported |
| PACE | `%ProgramFiles%\Go\bin` | `/usr/local/go/bin` |
| Rust | `%USERPROFILE%\.rust\bin` | `/usr/local/rust/bin` |
| Zig | `%USERPROFILE%\.zig` | `/usr/local/zig` |
| Bun | `%USERPROFILE%\.bun\bin` | `~/.bun/bin` |
| Rio | `%ProgramFiles%\Rio` (official MSI) | Not supported |
| Other executables | `%USERPROFILE%\.bin` | `/usr/local/bin` |

Tap finds installed packages at these configured locations, rather than searching PATH. On Linux, add the relevant binary directories to PATH to run the tools.

On Windows, `tap get` adds missing binary directories to your user PATH, even for packages that are already up to date. Open a new terminal to pick up changes. `tap rm` only removes entries Tap added and keeps shared directories such as `%USERPROFILE%\.bin` while they still contain commands, including `tap.exe`.

- **Linux:** Tap checks versions first and uses `sudo` only when an installation or self-update is needed and the destination requires it, with a retry if a later write fails. Already up-to-date packages and `get --dry` do not prompt for elevation.
- **Windows:** When installing, updating or removing Go, OpenSSL or Rio, Tap requests administrator approval through UAC for each machine-wide Windows Installer operation unless Tap is already elevated. Version checks, dry runs and MSVC SDK extraction do not request elevation.
- **Downloads:** SHA-256 checksums and installed versions are verified. Latest-version checks do not use the GitHub API. For a higher API request budget when fetching release assets, optionally add `github_token: "YOUR_TOKEN"` to `~/.config/tap.yml`. A non-empty `GITHUB_TOKEN` environment variable takes precedence.

### Package notes

- **MSVC (Windows x64)** — `tap get msvc` prints a link to the Microsoft Build Tools license terms and proceeds without prompting. By installing MSVC, you agree to those terms. Tap tracks the current VS 2022 channel version, including SDK updates. Historical tags are unavailable. Tap extracts Microsoft packages with Windows Installer (`msiexec /a`) and checks that a C++ program compiles and links before replacing the toolchain. This omits the Visual Studio IDE, Visual Studio Installer, MSBuild and CMake.
- With `%USERPROFILE%\.bin` on PATH, run `cl /EHsc hello.cpp` directly in Command Prompt or PowerShell. Tap installs native launchers for `cl`, `link`, `lib`, `dumpbin`, `nmake`, `ml64`, `rc` and `mt` in `.bin`. They set the compiler and SDK environment for each command automatically. No batch file or new terminal is needed.

- **Rust:** `tap get rust` installs stable `rustc`, Cargo and the host standard library independently of rustup. Use `tap get rust@1.90.0` for a specific release. Linux selects glibc or musl automatically and needs a C linker to build programs. Windows uses MSVC with the Windows SDK (`tap get msvc`).
- **PACE:** Requires the exact matching Go release. Use `tap get go pace` to update both in order. Replacing Go's directory on Linux removes PACE, so reinstall PACE afterwards if updating Go separately.
- **Companions:** `findutils` includes `find`, `locate`, `updatedb` and `xargs`; `age` includes `age-keygen`; PACE includes `compilepe` and `asmpe`. Companions are installed and removed together.
- **diffutils:** Uses a multi-call binary: `diffutils diff ...` or `diffutils cmp ...`.
- **Rio:** Windows uses the official MSI. Close all Rio windows and run Tap from another terminal to install, update or remove Rio. Linux extracts the executable from the upstream DEB; shared-library dependencies must already be installed, and desktop files, icons and terminfo are not installed. Linux selects Wayland or X11 from `XDG_SESSION_TYPE`, falling back to Wayland when `WAYLAND_DISPLAY` is set and X11 otherwise. Use `tap get rio:wayland` or `tap get rio:x11` to select explicitly. Both variants use the same Windows MSI.
- **Removal:** `rm` removes executables, or the complete toolchain directory for Go, MSVC, Rust and Zig. Bun's cache, configuration and other user data remain. Removing Go or Rio on Windows downloads the matching official MSI and requires an MSI-installed distribution.

## Add a package

Create a file such as `packages/example.yml`:

```yaml
# yaml-language-server: $schema=./schema.json

description: An example command-line tool
repository: owner/example
```

The filename supplies the package and binary names. Defaults are GitHub releases, a `v` tag prefix, `--version` arguments, both platforms and assets named `{binary}-{os}-{arch}{ext}`.

For platform-specific archives, add entries such as:

```yaml
platforms:
  linux-amd64:
    asset: example-{version}-linux.tar.gz
    executable: example/bin/example
  windows-amd64:
    asset: example-{version}-windows.zip
    executable: example/bin/example.exe
```

- See [`packages/schema.json`](packages/schema.json) for all fields and [`packages/`](packages/) for examples. The schema comment enables editor validation and completion.
- GitHub packages support raw executables and `.zip`, `.tar.gz`, `.tar.xz` or `.deb` archives. DEB extraction supports uncompressed, gzip or XZ data tar members; maintainer scripts are not run. Only the primary executable and configured companions are installed. Set `installer: msi` on a Windows platform entry to use an MSI instead, with an explicit executable `path`.
- Release assets must provide a SHA-256 digest or a configured checksum file. Go, MSVC, Rust and Zig use official checksum metadata.
- After changes, run `go generate ./...` and commit both the YAML and regenerated `packages_gen.go`.

## Build

Use the Go version declared in [`go.mod`](go.mod):

```sh
go generate ./...
go build -ldflags="-X main.Version=v1.2.3" .
```

Generation validates the package definitions and writes the catalog used by the build. Package files are not needed at runtime. Rebuild after changing definitions; omit the linker flag to build with the version `dev`.
