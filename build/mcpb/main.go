// SPDX-License-Identifier: AGPL-3.0-only

// Command mcpb packs one hirerelay binary into an MCP bundle (.mcpb), which Claude Desktop installs with a double
// click, and writes the ZIP of the skill to upload. GoReleaser runs it after it builds each target. It is a release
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
	errBadTarget  = errors.New("not a GoReleaser target such as darwin_arm64_v8.0")
	semverPattern = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z.-]+)?$`)
)

type options struct {
	version string
	target  string
	binary  string
	license string
	out     string
}

func main() {
	var opts options

	flag.StringVar(&opts.version, "version", "", "the version of the release, such as 0.1.0")
	flag.StringVar(&opts.target, "target", "", "the GoReleaser target of the binary, such as darwin_arm64_v8.0")
	flag.StringVar(&opts.binary, "binary", "", "the path of the binary")
	flag.StringVar(&opts.license, "license", "LICENSE", "the license file to put in the bundle")
	flag.StringVar(&opts.out, "out", "dist/mcpb", "the folder for the bundle and the ZIP of the skill")
	flag.Parse()

	if err := run(os.Stdout, opts); err != nil {
		fmt.Fprintln(os.Stderr, "mcpb:", err)
		os.Exit(1)
	}
}

// run writes the ZIP of the skill and, for a target of Claude Desktop, the bundle of the binary to opts.out. It prints
// the path of each file that it writes.
func run(stdout io.Writer, opts options) error {
	if !semverPattern.MatchString(opts.version) {
		return fmt.Errorf("version %q is not a semantic version such as 0.1.0", opts.version)
	}

	target, err := parseTarget(opts.target)
	if err != nil {
		return err
	}

	if err := writeSkillArchive(stdout, opts.out); err != nil {
		return err
	}

	if !target.runsClaudeDesktop() {
		_, err := fmt.Fprintf(stdout, "no bundle for %s: Claude Desktop does not run on %s\n", opts.target, target.goos)

		return err
	}

	license, err := os.ReadFile(opts.license)
	if err != nil {
		return fmt.Errorf("read the license: %w", err)
	}

	binary, err := os.ReadFile(opts.binary)
	if err != nil {
		return fmt.Errorf("read the binary: %w", err)
	}

	registry := tools.New(nil, nil, nil, nil, nil, nil, nil, nil, nil)
	path := filepath.Join(opts.out, fmt.Sprintf("hirerelay-%s-%s-%s.mcpb", opts.version, target.goos, target.goarch))

	if err := writeBundle(path, manifestFor(opts.version, target, registry), target, binary, license); err != nil {
		return err
	}

	_, err = fmt.Fprintln(stdout, path)

	return err
}

// writeSkillArchive writes the ZIP of the skill to a temporary file and renames it. The build hooks of all targets
// write the same bytes and can run at the same time, and the rename replaces the file in one step.
func writeSkillArchive(stdout io.Writer, out string) error {
	archive, err := harness.SkillArchive(harness.Skill{Name: guidance.SkillName, Content: []byte(guidance.Skill())})
	if err != nil {
		return err
	}

	if err := os.MkdirAll(out, 0o755); err != nil {
		return fmt.Errorf("make %s: %w", out, err)
	}

	file, err := os.CreateTemp(out, ".skill-*.zip")
	if err != nil {
		return fmt.Errorf("write the ZIP of the skill: %w", err)
	}

	_, err = file.Write(archive)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}

	path := filepath.Join(out, guidance.SkillName+"-skill.zip")
	if err == nil {
		err = os.Rename(file.Name(), path)
	}

	if err != nil {
		_ = os.Remove(file.Name())

		return fmt.Errorf("write the ZIP of the skill: %w", err)
	}

	_, err = fmt.Fprintln(stdout, path)

	return err
}

// target is a platform that Go builds for, such as darwin and arm64.
type target struct {
	goos   string
	goarch string
}

// parseTarget reads a GoReleaser target: the OS, the architecture and, for some architectures, a variant.
func parseTarget(name string) (target, error) {
	parts := strings.Split(name, "_")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return target{}, fmt.Errorf("%w: %q", errBadTarget, name)
	}

	return target{goos: parts[0], goarch: parts[1]}, nil
}

func (t target) runsClaudeDesktop() bool {
	return t.goos == "darwin" || t.goos == "windows"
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
