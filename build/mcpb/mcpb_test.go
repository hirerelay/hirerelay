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

	registry := tools.New(nil, nil, nil, nil, nil, nil, nil, nil, nil)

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

	t.Run("writes the bundle of a macOS binary and the ZIP of the skill", func(t *testing.T) {
		t.Parallel()

		opts := testOptions(t, "darwin_arm64_v8.0", "hirerelay", "mac binary")

		var stdout bytes.Buffer
		if err := run(&stdout, opts); err != nil {
			t.Fatalf("run: %v", err)
		}

		bundle := filepath.Join(opts.out, "hirerelay-0.1.0-darwin-arm64.mcpb")
		for _, path := range []string{bundle, filepath.Join(opts.out, "hirerelay-skill.zip")} {
			if !strings.Contains(stdout.String(), path) {
				t.Errorf("output does not name %s:\n%s", path, stdout.String())
			}
		}

		files := readZip(t, bundle)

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

		skill := readZip(t, filepath.Join(opts.out, "hirerelay-skill.zip"))
		if len(skill["hirerelay/SKILL.md"].content) == 0 {
			t.Errorf("the ZIP of the skill has no hirerelay/SKILL.md: %v", skill)
		}
	})

	t.Run("writes only the ZIP of the skill for Linux", func(t *testing.T) {
		t.Parallel()

		opts := testOptions(t, "linux_amd64_v1", "hirerelay", "linux binary")

		var stdout bytes.Buffer
		if err := run(&stdout, opts); err != nil {
			t.Fatalf("run: %v", err)
		}

		entries, err := os.ReadDir(opts.out)
		if err != nil || len(entries) != 1 || entries[0].Name() != "hirerelay-skill.zip" {
			t.Fatalf("out = %v, %v; want only hirerelay-skill.zip", entries, err)
		}

		if !strings.Contains(stdout.String(), "no bundle for linux_amd64_v1") {
			t.Errorf("output = %q, want the reason for no bundle", stdout.String())
		}
	})

	t.Run("refuses a version that is not semantic", func(t *testing.T) {
		t.Parallel()

		opts := testOptions(t, "darwin_arm64_v8.0", "hirerelay", "mac binary")
		opts.version = "v0.1"

		if err := run(io.Discard, opts); err == nil || !strings.Contains(err.Error(), "0.1.0") {
			t.Fatalf("err = %v, want an error with an example version", err)
		}
	})

	t.Run("refuses a target without an architecture", func(t *testing.T) {
		t.Parallel()

		opts := testOptions(t, "darwin", "hirerelay", "mac binary")

		if err := run(io.Discard, opts); !errors.Is(err, errBadTarget) {
			t.Fatalf("err = %v, want errBadTarget", err)
		}
	})
}

func testOptions(t *testing.T, target, binaryName, binary string) options {
	t.Helper()

	return options{
		version: "0.1.0",
		target:  target,
		binary:  writeTempFile(t, binaryName, binary),
		license: writeTempFile(t, "LICENSE", "license text"),
		out:     filepath.Join(t.TempDir(), "mcpb"),
	}
}

type zipFile struct {
	content []byte
	mode    os.FileMode
}

func readZip(t *testing.T, path string) map[string]zipFile {
	t.Helper()

	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = archive.Close() }()

	files := make(map[string]zipFile)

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

		files[file.Name] = zipFile{content: content, mode: file.Mode()}
	}

	return files
}

func writeTempFile(t *testing.T, name, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}

	return path
}
