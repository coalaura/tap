//go:build linux

package main

func GoFileKind() string {
	return "archive"
}

func GoFileExtension() string {
	return ".tar.gz"
}

func RustPlatform() string {
	if missingGlibcLoader() {
		return "x86_64-unknown-linux-musl"
	}

	return "x86_64-unknown-linux-gnu"
}

func ZigPlatform() string {
	return "x86_64-linux"
}

func ZigFileExtension() string {
	return ".tar.xz"
}
