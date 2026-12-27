// SPDX-License-Identifier: AGPL-3.0-only

package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

const backupSuffix = ".hirerelay-backup"

var ErrNotInstalled = errors.New("not installed")

// State tells if hirerelay is in the MCP configuration of a harness. Outdated means an entry with a different command,
// for example the path of an old binary.
type State string

const (
	StateConnected    State = "connected"
	StateOutdated     State = "outdated"
	StateNotConnected State = "not-connected"
	StateNotInstalled State = "not-installed"
	StateUnsupported  State = "unsupported"
)

// SkillState tells if the skills folder of a harness has the current hirerelay skill. SkillFromServer means that the
// harness gets the skill from the MCP server, and SkillNone that the harness has no skills folder.
type SkillState string

const (
	SkillNone       SkillState = "none"
	SkillCurrent    SkillState = "current"
	SkillOutdated   SkillState = "outdated"
	SkillMissing    SkillState = "missing"
	SkillFromServer SkillState = "from-server"
)

// Skill is the Agent Skill that Connect writes to the skills folder of a harness, in a folder named after the skill.
type Skill struct {
	Name    string
	Content []byte
}

type Status struct {
	Harness   Name
	Path      string
	State     State
	SkillPath string
	Skill     SkillState
	Err       error
}

// Change tells what Connect did, or what it would do in a dry run. Path is the configuration file, and Backup is the
// copy of the file before the change. Commands are the programs that Connect runs instead of a file change. SkillPath
// is the SKILL.md that Connect writes, or "" for a harness without a skills folder. Unchanged and SkillUnchanged tell
// that the entry and the skill were current already.
type Change struct {
	Harness        Name
	Path           string
	Backup         string
	Entry          string
	Commands       [][]string
	Unchanged      bool
	SkillPath      string
	SkillUnchanged bool
}

// IsUnchanged tells that Connect found the entry and the skill current, so it changed nothing.
func (c Change) IsUnchanged() bool {
	return c.Unchanged && (c.SkillPath == "" || c.SkillUnchanged)
}

// CommandFunc runs a program and gives its combined output.
type CommandFunc func(ctx context.Context, name string, args ...string) ([]byte, error)

// LookPathFunc finds a program on PATH, as exec.LookPath does.
type LookPathFunc func(file string) (string, error)

// Connector adds hirerelay to the MCP configuration of a harness. It edits the documented configuration file of the
// harness. For Claude Code it runs the claude command, because Claude Code keeps its state in the same file.
type Connector struct {
	environment Environment
	skill       Skill
	runCommand  CommandFunc
	lookPath    LookPathFunc
}

func NewConnector(environment Environment, skill Skill, runCommand CommandFunc, lookPath LookPathFunc) *Connector {
	return &Connector{environment: environment, skill: skill, runCommand: runCommand, lookPath: lookPath}
}

// Statuses gives the state of every harness except Generic. It does not change any file.
func (c *Connector) Statuses(server Server) []Status {
	statuses := make([]Status, 0, len(names)-1)

	for _, name := range names {
		if name != Generic {
			statuses = append(statuses, c.status(name, server))
		}
	}

	return statuses
}

func (c *Connector) status(name Name, server Server) Status {
	path, err := c.environment.ConfigPath(name)
	if errors.Is(err, ErrUnsupported) {
		return Status{Harness: name, State: StateUnsupported, Skill: SkillNone, Err: err}
	}

	status := Status{Harness: name, Path: path, Skill: SkillNone}
	if err != nil {
		status.Err = err
		return status
	}

	installed, err := c.isInstalled(name, path)
	if err != nil {
		status.Err = err
		return status
	}

	if !installed {
		status.State = StateNotInstalled
		return status
	}

	content, err := readOptionalFile(path)
	if err != nil {
		status.Err = err
		return status
	}

	matches, found, err := entryOf(name, content, server)

	switch {
	case err != nil:
		status.Err = fmt.Errorf("read %s: %w", path, err)
	case matches:
		status.State = StateConnected
	case found:
		status.State = StateOutdated
	default:
		status.State = StateNotConnected
	}

	if status.Err == nil {
		status.SkillPath, status.Skill, status.Err = c.skillState(name)
	}

	return status
}

func (c *Connector) skillState(name Name) (string, SkillState, error) {
	if name == ClaudeCode {
		return "", SkillFromServer, nil
	}

	path, err := c.environment.SkillPath(name, c.skill.Name)
	if err != nil || path == "" {
		return "", SkillNone, err
	}

	content, err := readOptionalFile(path)

	switch {
	case err != nil:
		return path, SkillNone, fmt.Errorf("read %s: %w", path, err)
	case content == nil:
		return path, SkillMissing, nil
	case bytes.Equal(content, c.skill.Content):
		return path, SkillCurrent, nil
	default:
		return path, SkillOutdated, nil
	}
}

// Connect adds hirerelay to the MCP configuration of the harness, or replaces an outdated entry. Before it changes a
// configuration file, it copies the file to <file>.hirerelay-backup. It also writes the skill to the skills folder of
// the harness and replaces an outdated one: the folder of the skill belongs to hirerelay, so it has no backup. In a dry
// run it changes nothing and runs nothing.
func (c *Connector) Connect(ctx context.Context, name Name, server Server, dryRun bool) (Change, error) {
	path, err := c.environment.ConfigPath(name)
	if err != nil {
		return Change{}, err
	}

	switch name {
	case Generic:
		entry, err := setJSONServer(nil, ServerName, server)
		return Change{Harness: name, Entry: string(entry)}, err
	case ClaudeCode:
		return c.connectClaudeCode(ctx, path, server, dryRun)
	case ClaudeDesktop, Codex, Gemini, Antigravity, Grok:
		return c.connectFile(name, path, server, dryRun)
	}

	return Change{}, fmt.Errorf("%w %q", ErrUnknownHarness, name)
}

func (c *Connector) connectFile(name Name, path string, server Server, dryRun bool) (Change, error) {
	installed, err := c.isInstalled(name, path)
	if err != nil {
		return Change{}, err
	}

	if !installed {
		return Change{}, fmt.Errorf("%s is %w: %s does not exist", name.Title(), ErrNotInstalled, filepath.Dir(path))
	}

	path, err = resolveLink(path)
	if err != nil {
		return Change{}, err
	}

	content, err := readOptionalFile(path)
	if err != nil {
		return Change{}, err
	}

	change := Change{Harness: name, Path: path, Entry: entryText(name, server)}

	matches, _, err := entryOf(name, content, server)
	if err != nil {
		return Change{}, fmt.Errorf("read %s: %w; print the entry with: hirerelay connect generic", path, err)
	}

	change.Unchanged = matches

	var updated []byte

	if !matches {
		updated, err = editedContent(name, content, server)
		if err != nil {
			return Change{}, fmt.Errorf("change %s: %w; print the entry with: hirerelay connect generic", path, err)
		}

		if content != nil {
			change.Backup = path + backupSuffix
		}
	}

	var skill SkillState

	change.SkillPath, skill, err = c.skillState(name)
	if err != nil {
		return Change{}, err
	}

	change.SkillUnchanged = skill == SkillCurrent

	if dryRun {
		return change, nil
	}

	if !change.Unchanged {
		if err := writeWithBackup(path, change.Backup, content, updated); err != nil {
			return Change{}, err
		}
	}

	if change.SkillPath != "" && !change.SkillUnchanged {
		return change, c.writeSkill(change.SkillPath)
	}

	return change, nil
}

func (c *Connector) writeSkill(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("make the folder of the skill: %w", err)
	}

	path, err := resolveLink(path)
	if err != nil {
		return err
	}

	return writeWithBackup(path, "", nil, c.skill.Content)
}

func (c *Connector) connectClaudeCode(ctx context.Context, path string, server Server, dryRun bool) (Change, error) {
	addCommand := []string{"claude", "mcp", "add", "--scope", "user", ServerName, "--", server.Command}
	add := slices.Concat(addCommand, server.Args)
	change := Change{Harness: ClaudeCode, Path: path, Commands: [][]string{add}}

	status := c.status(ClaudeCode, server)
	if status.Err != nil {
		return Change{}, status.Err
	}

	switch status.State {
	case StateConnected:
		change.Unchanged = true
		return change, nil
	case StateOutdated:
		remove := []string{"claude", "mcp", "remove", "--scope", "user", ServerName}
		change.Commands = [][]string{remove, add}
	case StateNotConnected, StateNotInstalled, StateUnsupported:
	}

	if dryRun {
		return change, nil
	}

	for _, command := range change.Commands {
		commandLine := strings.Join(command, " ")

		output, err := c.runCommand(ctx, command[0], command[1:]...)
		if errors.Is(err, exec.ErrNotFound) {
			return Change{}, fmt.Errorf("the claude command is not on PATH, so Claude Code is %w; run it yourself: %s",
				ErrNotInstalled, commandLine)
		}

		if err != nil {
			return Change{}, fmt.Errorf("%s: %w: %s", commandLine, err, strings.TrimSpace(string(output)))
		}
	}

	return change, nil
}

func (c *Connector) isInstalled(name Name, path string) (bool, error) {
	if name == ClaudeCode {
		if _, err := c.lookPath("claude"); err == nil {
			return true, nil
		}

		return exists(path)
	}

	return exists(filepath.Dir(path))
}

// entryOf tells if the configuration has a hirerelay entry and if the entry starts server.
func entryOf(name Name, content []byte, server Server) (matches, found bool, err error) {
	if usesTOML(name) {
		lines, found, err := tomlServer(content, ServerName)
		return found && slices.Equal(lines, tomlServerLines(server)), found, err
	}

	current, found, err := jsonServer(content, ServerName)
	isSame := current.Command == server.Command && slices.Equal(current.Args, server.Args)

	return found && isSame, found, err
}

func editedContent(name Name, content []byte, server Server) ([]byte, error) {
	if usesTOML(name) {
		return setTOMLServer(content, ServerName, server)
	}

	return setJSONServer(content, ServerName, server)
}

func usesTOML(name Name) bool {
	return name == Codex || name == Grok
}

func entryText(name Name, server Server) string {
	if usesTOML(name) {
		return strings.Join(tomlTable(ServerName, server), "\n")
	}

	entry := map[string]jsonEntry{ServerName: jsonEntry(server)}
	text, _ := json.MarshalIndent(entry, "", "  ")

	return string(text)
}

// writeWithBackup copies the old content to backup first. Then it writes the new content to a temporary file and
// renames it, so that a harness never reads a half-written file.
func writeWithBackup(path, backup string, old, updated []byte) error {
	mode := fs.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}

	if backup != "" {
		if err := os.WriteFile(backup, old, mode); err != nil {
			return fmt.Errorf("back up %s: %w", path, err)
		}
	}

	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	defer func() { _ = os.Remove(file.Name()) }()

	_, err = file.Write(updated)
	if err == nil {
		err = file.Chmod(mode)
	}

	if err == nil {
		err = file.Sync()
	}

	if closeErr := file.Close(); err == nil {
		err = closeErr
	}

	if err == nil {
		err = os.Rename(file.Name(), path)
	}

	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	return nil
}

// resolveLink gives the file that a symbolic link points to, so that a configuration file from a dotfiles folder stays
// a link after the change.
func resolveLink(path string) (string, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && info.Mode()&fs.ModeSymlink == 0) {
		return path, nil
	}

	if err != nil {
		return "", err
	}

	return filepath.EvalSymlinks(path)
}

func readOptionalFile(path string) ([]byte, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	return content, err
}

func exists(path string) (bool, error) {
	_, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}

	return err == nil, err
}
