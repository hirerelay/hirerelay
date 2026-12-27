// SPDX-License-Identifier: AGPL-3.0-only

// Package harness connects hirerelay to AI harnesses. It knows where each harness keeps its MCP servers and its skills,
// and changes only the hirerelay entry and the hirerelay skill there.
package harness

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// ServerName is the name of hirerelay in the MCP configuration of a harness.
const ServerName = "hirerelay"

// Name is a harness that connect knows. Generic is any other MCP client: connect only prints an entry for it.
type Name string

const (
	ClaudeDesktop Name = "claude-desktop"
	Codex         Name = "codex"
	Gemini        Name = "gemini"
	Antigravity   Name = "antigravity"
	ClaudeCode    Name = "claude-code"
	Grok          Name = "grok"
	Generic       Name = "generic"
)

var (
	ErrUnknownHarness = errors.New("unknown harness")
	ErrUnsupported    = errors.New("not available on this computer")
)

var names = []Name{ClaudeDesktop, Codex, Gemini, Antigravity, ClaudeCode, Grok, Generic}

func Names() []Name {
	return slices.Clone(names)
}

func ParseName(s string) (Name, error) {
	name := Name(strings.ToLower(strings.TrimSpace(s)))
	if !slices.Contains(names, name) {
		return "", fmt.Errorf("%w %q; use one of: %s", ErrUnknownHarness, s, joinNames(names))
	}

	return name, nil
}

func joinNames(values []Name) string {
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = string(value)
	}

	return strings.Join(parts, ", ")
}

// Title gives the name of the harness as its vendor writes it.
func (n Name) Title() string {
	switch n {
	case ClaudeDesktop:
		return "Claude Desktop"
	case Codex:
		return "Codex"
	case Gemini:
		return "Gemini CLI"
	case Antigravity:
		return "Antigravity"
	case ClaudeCode:
		return "Claude Code"
	case Grok:
		return "Grok Build"
	case Generic:
		return "an MCP client"
	}

	return string(n)
}

// Server is the command that a harness runs to start hirerelay.
type Server struct {
	Command string
	Args    []string
}

// Environment tells where the harnesses keep their configuration on this computer.
type Environment struct {
	GOOS            string
	Home            string
	AppData         string
	CodexHome       string
	ClaudeConfigDir string
	GrokHome        string
}

func CurrentEnvironment() Environment {
	home, _ := os.UserHomeDir()

	return Environment{
		GOOS:            runtime.GOOS,
		Home:            home,
		AppData:         os.Getenv("APPDATA"),
		CodexHome:       os.Getenv("CODEX_HOME"),
		ClaudeConfigDir: os.Getenv("CLAUDE_CONFIG_DIR"),
		GrokHome:        os.Getenv("GROK_HOME"),
	}
}

// ConfigPath gives the file where the harness keeps its MCP servers. Generic has no file, so its path is "".
func (e Environment) ConfigPath(name Name) (string, error) {
	switch name {
	case ClaudeDesktop:
		return e.claudeDesktopPath()
	case Codex:
		if e.CodexHome != "" {
			return filepath.Join(e.CodexHome, "config.toml"), nil
		}

		return e.homePath(".codex", "config.toml")
	case Gemini:
		return e.homePath(".gemini", "settings.json")
	case Antigravity:
		return e.homePath(".gemini", "config", "mcp_config.json")
	case ClaudeCode:
		if e.ClaudeConfigDir != "" {
			return filepath.Join(e.ClaudeConfigDir, ".claude.json"), nil
		}

		return e.homePath(".claude.json")
	case Grok:
		if e.GrokHome != "" {
			return filepath.Join(e.GrokHome, "config.toml"), nil
		}

		return e.homePath(".grok", "config.toml")
	case Generic:
		return "", nil
	}

	return "", fmt.Errorf("%w %q", ErrUnknownHarness, name)
}

// SkillPath gives the file of the skill that connect writes for the harness, or "" for a harness that needs no file.
// For most harnesses it is the SKILL.md in the skills folder of the user; Codex, Gemini CLI and Grok Build read the
// same folder, ~/.agents/skills. Claude Desktop takes a skill only as an upload, so its file is a ZIP in the Downloads
// folder. Claude Code gets the skill from the MCP server.
func (e Environment) SkillPath(name Name, skill string) (string, error) {
	switch name {
	case Codex, Gemini, Grok:
		return e.homePath(".agents", "skills", skill, "SKILL.md")
	case Antigravity:
		return e.homePath(".gemini", "config", "skills", skill, "SKILL.md")
	case ClaudeDesktop:
		return e.homePath("Downloads", skill+"-skill.zip")
	case ClaudeCode, Generic:
		return "", nil
	}

	return "", fmt.Errorf("%w %q", ErrUnknownHarness, name)
}

// TakesSkillUpload tells that the harness takes a skill only as a file that the user uploads.
func (n Name) TakesSkillUpload() bool {
	return n == ClaudeDesktop
}

func (e Environment) claudeDesktopPath() (string, error) {
	const file = "claude_desktop_config.json"

	switch e.GOOS {
	case "darwin":
		return e.homePath("Library", "Application Support", "Claude", file)
	case "windows":
		if e.AppData == "" {
			return "", fmt.Errorf("%w: APPDATA is not set", ErrUnsupported)
		}

		return filepath.Join(e.AppData, "Claude", file), nil
	default:
		return "", fmt.Errorf("%w: Claude Desktop runs on macOS and Windows only", ErrUnsupported)
	}
}

func (e Environment) homePath(parts ...string) (string, error) {
	if e.Home == "" {
		return "", fmt.Errorf("%w: hirerelay cannot find the home folder", ErrUnsupported)
	}

	return filepath.Join(append([]string{e.Home}, parts...)...), nil
}
