// SPDX-License-Identifier: AGPL-3.0-only

// Command mcpb packs the hirerelay binaries into MCP bundles (.mcpb), which Claude Desktop installs with a double
// click, and writes the ZIP of the skill to upload. make mcpb builds the binaries and then runs it. It is a release
// tool: the product does not contain it.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/hirerelay/hirerelay/internal/guidance"
	"github.com/hirerelay/hirerelay/internal/harness"
	"github.com/hirerelay/hirerelay/internal/tools"
)

var (
	errNoBinaries        = errors.New("no binaries")
	errUnsupportedTarget = errors.New("not a target of Claude Desktop")
	semverPattern        = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z.-]+)?$`)
)

func main() {
	version := flag.String("version", "", "the version of the release, such as 0.1.0")
	binaries := flag.String("bin", "dist/bin", "the folder with a <goos>-<goarch> folder for each binary")
	out := flag.String("out", "dist", "the folder for the bundles and the ZIP of the skill")
	license := flag.String("license", "LICENSE", "the license file to put in each bundle")
	flag.Parse()

	if err := run(os.Stdout, *version, *binaries, *out, *license); err != nil {
		fmt.Fprintln(os.Stderr, "mcpb:", err)
		os.Exit(1)
	}
}

// run writes one bundle for each binary in binaries and the ZIP of the skill to out, and prints the path of each file
// that it writes.
func run(stdout io.Writer, version, binaries, out, licensePath string) error {
	if !semverPattern.MatchString(version) {
		return fmt.Errorf("version %q is not a semantic version such as 0.1.0", version)
	}

	license, err := os.ReadFile(licensePath)
	if err != nil {
		return fmt.Errorf("read the license: %w", err)
	}

	entries, err := os.ReadDir(binaries)
	if err != nil {
		return fmt.Errorf("read the binaries: %w", err)
	}

	registry := tools.New(nil, nil, nil, nil, nil, nil, nil)
	written := 0

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		target, err := parseTarget(entry.Name())
		if err != nil {
			return err
		}

		binary, err := os.ReadFile(filepath.Join(binaries, entry.Name(), target.binaryName()))
		if err != nil {
			return fmt.Errorf("read the binary for %s: %w", entry.Name(), err)
		}

		path := filepath.Join(out, fmt.Sprintf("hirerelay-%s-%s.mcpb", version, entry.Name()))
		if err := writeBundle(path, manifestFor(version, target, registry), target, binary, license); err != nil {
			return err
		}

		if _, err := fmt.Fprintln(stdout, path); err != nil {
			return err
		}

		written++
	}

	if written == 0 {
		return fmt.Errorf("%w in %s; build them with make mcpb", errNoBinaries, binaries)
	}

	return writeSkillArchive(stdout, out)
}

func writeSkillArchive(stdout io.Writer, out string) error {
	archive, err := harness.SkillArchive(harness.Skill{Name: guidance.SkillName, Content: []byte(guidance.Skill())})
	if err != nil {
		return err
	}

	path := filepath.Join(out, guidance.SkillName+"-skill.zip")
	if err := os.WriteFile(path, archive, 0o644); err != nil {
		return fmt.Errorf("write the ZIP of the skill: %w", err)
	}

	_, err = fmt.Fprintln(stdout, path)

	return err
}

// target is a platform that Go builds for, such as darwin-arm64.
type target struct {
	goos   string
	goarch string
}

func parseTarget(name string) (target, error) {
	goos, goarch, _ := strings.Cut(name, "-")
	if (goos != "darwin" && goos != "windows") || goarch == "" {
		return target{}, fmt.Errorf("%w: %q; use darwin-<arch> or windows-<arch>", errUnsupportedTarget, name)
	}

	return target{goos: goos, goarch: goarch}, nil
}

func (t target) binaryName() string {
	if t.goos == "windows" {
		return "hirerelay.exe"
	}

	return "hirerelay"
}

// platform is the name of the operating system in a bundle manifest, which is the Node.js name.
func (t target) platform() string {
	if t.goos == "windows" {
		return "win32"
	}

	return t.goos
}
