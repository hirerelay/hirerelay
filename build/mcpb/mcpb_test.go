// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/tools"
)

func TestManifestFor(t *testing.T) {
	t.Parallel()

	registry := tools.New(nil, nil, nil, nil, nil, nil, nil)

	t.Run("starts the binary of macOS from the folder of the bundle", func(t *testing.T) {
		t.Parallel()

		got := manifestFor("0.1.0", target{goos: "darwin", goarch: "arm64"}, registry)

		if got.ManifestVersion != "0.3" || got.Name != "hirerelay" || got.Version != "0.1.0" || got.Author.Name == "" ||
			got.Description == "" {
			t.Errorf("manifest = %+v, want the required fields", got)
		}

		if got.Server.Type != "binary" || got.Server.EntryPoint != "server/hirerelay" ||
			got.Server.MCPConfig.Command != "${__dirname}/server/hirerelay" ||
			!slices.Equal(got.Server.MCPConfig.Args, []string{"mcp"}) {
			t.Errorf("server = %+v, want the binary started with mcp", got.Server)
		}

		if !slices.Equal(got.Compatibility.Platforms, []string{"darwin"}) {
			t.Errorf("platforms = %v, want darwin", got.Compatibility.Platforms)
		}
	})

	t.Run("starts the exe on Windows", func(t *testing.T) {
		t.Parallel()

		got := manifestFor("0.1.0", target{goos: "windows", goarch: "amd64"}, registry)

		if got.Server.MCPConfig.Command != "${__dirname}/server/hirerelay.exe" ||
			!slices.Equal(got.Compatibility.Platforms, []string{"win32"}) {
			t.Errorf("command = %q, platforms = %v; want the exe on win32",
				got.Server.MCPConfig.Command, got.Compatibility.Platforms)
		}
	})

	t.Run("lists each tool of the registry", func(t *testing.T) {
		t.Parallel()

		got := manifestFor("0.1.0", target{goos: "darwin", goarch: "amd64"}, registry)

		if len(got.Tools) != len(registry) {
			t.Fatalf("tools = %d, want %d", len(got.Tools), len(registry))
		}

		for i, listed := range got.Tools {
			if listed.Name != registry[i].Name || listed.Description != registry[i].Description {
				t.Errorf("tool %d = %q, want %q with its description", i, listed.Name, registry[i].Name)
			}
		}
	})
}

func TestRun(t *testing.T) {
	t.Parallel()

	t.Run("writes a bundle for each binary and the ZIP of the skill", func(t *testing.T) {
		t.Parallel()

		binaries, license := t.TempDir(), writeTempFile(t, "LICENSE", "license text")
		writeBinary(t, binaries, "darwin-arm64", "hirerelay", "mac binary")
		writeBinary(t, binaries, "windows-amd64", "hirerelay.exe", "windows binary")
		out := t.TempDir()

		var stdout bytes.Buffer
		if err := run(&stdout, "0.1.0", binaries, out, license); err != nil {
			t.Fatalf("run: %v", err)
		}

		for _, name := range []string{
			"hirerelay-0.1.0-darwin-arm64.mcpb",
			"hirerelay-0.1.0-windows-amd64.mcpb",
			"hirerelay-skill.zip",
		} {
			if !strings.Contains(stdout.String(), filepath.Join(out, name)) {
				t.Errorf("output does not name %s:\n%s", name, stdout.String())
			}
		}

		files := readBundle(t, filepath.Join(out, "hirerelay-0.1.0-darwin-arm64.mcpb"))

		if string(files["server/hirerelay"].content) != "mac binary" || files["server/hirerelay"].mode.Perm() != 0o755 {
			t.Errorf("binary = %q with mode %v, want the mac binary with mode 755",
				files["server/hirerelay"].content, files["server/hirerelay"].mode)
		}

		if string(files["LICENSE"].content) != "license text" {
			t.Errorf("LICENSE = %q, want the license", files["LICENSE"].content)
		}

		var decoded manifest
		if err := json.Unmarshal(files["manifest.json"].content, &decoded); err != nil || decoded.Version != "0.1.0" {
			t.Errorf("manifest.json = %s, %v; want version 0.1.0", files["manifest.json"].content, err)
		}
	})

	t.Run("refuses a version that is not semantic", func(t *testing.T) {
		t.Parallel()

		err := run(io.Discard, "v0.1", t.TempDir(), t.TempDir(), writeTempFile(t, "LICENSE", "license text"))
		if err == nil || !strings.Contains(err.Error(), "0.1.0") {
			t.Fatalf("err = %v, want an error with an example version", err)
		}
	})

	t.Run("refuses a target that Claude Desktop does not run on", func(t *testing.T) {
		t.Parallel()

		binaries := t.TempDir()
		writeBinary(t, binaries, "linux-amd64", "hirerelay", "linux binary")

		err := run(io.Discard, "0.1.0", binaries, t.TempDir(), writeTempFile(t, "LICENSE", "license text"))
		if !errors.Is(err, errUnsupportedTarget) {
			t.Fatalf("err = %v, want errUnsupportedTarget", err)
		}
	})

	t.Run("refuses a folder without binaries", func(t *testing.T) {
		t.Parallel()

		err := run(io.Discard, "0.1.0", t.TempDir(), t.TempDir(), writeTempFile(t, "LICENSE", "license text"))
		if !errors.Is(err, errNoBinaries) {
			t.Fatalf("err = %v, want errNoBinaries", err)
		}
	})
}

type bundleFile struct {
	content []byte
	mode    os.FileMode
}

func readBundle(t *testing.T, path string) map[string]bundleFile {
	t.Helper()

	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = archive.Close() }()

	files := make(map[string]bundleFile)

	for _, file := range archive.File {
		reader, err := file.Open()
		if err != nil {
			t.Fatalf("open %s: %v", file.Name, err)
		}

		content, err := io.ReadAll(reader)
		_ = reader.Close()

		if err != nil {
			t.Fatalf("read %s: %v", file.Name, err)
		}

		files[file.Name] = bundleFile{content: content, mode: file.Mode()}
	}

	return files
}

func writeBinary(t *testing.T, binaries, target, name, content string) {
	t.Helper()

	folder := filepath.Join(binaries, target)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatalf("make %s: %v", folder, err)
	}

	if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o755); err != nil {
		t.Fatalf("write the binary: %v", err)
	}
}

func writeTempFile(t *testing.T, name, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}

	return path
}
