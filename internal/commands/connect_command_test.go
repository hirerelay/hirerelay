// SPDX-License-Identifier: AGPL-3.0-only

package commands_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/commands"
	"github.com/hirerelay/hirerelay/internal/harness"
)

type fixedConnector struct {
	statuses []harness.Status
	change   harness.Change
	dryRuns  []bool
}

func (f *fixedConnector) Statuses(harness.Server) []harness.Status {
	return f.statuses
}

func (f *fixedConnector) Connect(_ context.Context, name harness.Name, _ harness.Server, dryRun bool) (
	harness.Change, error,
) {
	f.dryRuns = append(f.dryRuns, dryRun)
	change := f.change
	change.Harness = name

	return change, nil
}

func installedServer() (harness.Server, error) {
	return harness.Server{Command: "/opt/homebrew/bin/hirerelay", Args: []string{"mcp"}}, nil
}

func runConnect(t *testing.T, connector *fixedConnector, name string, dryRun bool) (string, error) {
	t.Helper()

	var out bytes.Buffer
	err := commands.NewConnectCommand(connector, installedServer, &out).Run(t.Context(), name, dryRun)

	return out.String(), err
}

func requireLines(t *testing.T, text string, wants ...string) {
	t.Helper()

	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("output does not contain %q:\n%s", want, text)
		}
	}
}

func TestConnectCommand(t *testing.T) {
	t.Parallel()

	fileChange := harness.Change{
		Path:   "/Users/anna/.codex/config.toml",
		Backup: "/Users/anna/.codex/config.toml.hirerelay-backup",
		Entry:  "[mcp_servers.hirerelay]",
	}

	t.Run("without a harness shows the state of each harness", func(t *testing.T) {
		t.Parallel()

		connector := &fixedConnector{statuses: []harness.Status{
			{
				Harness: harness.Codex,
				Path:    "/Users/anna/.codex/config.toml",
				State:   harness.StateConnected,
				Skill:   harness.SkillCurrent,
			},
			{Harness: harness.Gemini, State: harness.StateOutdated, Skill: harness.SkillOutdated},
			{Harness: harness.Grok, State: harness.StateNotInstalled, Skill: harness.SkillNone},
			{Harness: harness.Antigravity, State: harness.StateConnected, Skill: harness.SkillMissing},
			{Harness: harness.ClaudeCode, Skill: harness.SkillFromServer, Err: errors.New("bad JSON\x1b[2J")},
		}}

		out, err := runConnect(t, connector, "", false)
		if err != nil {
			t.Fatalf("run: %v", err)
		}

		requireLines(t, out, "SKILL", "codex", "connected", "installed", "run connect again", "not installed",
			"from the MCP server", "cannot read: bad JSON", "hirerelay connect <harness>", "hirerelay connect generic")

		if strings.Contains(out, "\x1b") {
			t.Errorf("output keeps control characters: %q", out)
		}
	})

	t.Run("a change names the file, the backup, the entry and how to reload", func(t *testing.T) {
		t.Parallel()

		out, err := runConnect(t, &fixedConnector{change: fileChange}, "codex", false)
		if err != nil {
			t.Fatalf("run: %v", err)
		}

		requireLines(t, out, "Connected Codex", fileChange.Path, fileChange.Backup, fileChange.Entry,
			"Start a new Codex session")
	})

	t.Run("a dry run says that nothing changed", func(t *testing.T) {
		t.Parallel()

		connector := &fixedConnector{change: fileChange}

		out, err := runConnect(t, connector, "codex", true)
		if err != nil {
			t.Fatalf("run: %v", err)
		}

		requireLines(t, out, "Dry run", fileChange.Path, fileChange.Backup, "Nothing changed.")

		if len(connector.dryRuns) != 1 || !connector.dryRuns[0] {
			t.Fatalf("dry runs = %v, want the dry run passed to the connector", connector.dryRuns)
		}
	})

	t.Run("Claude Code shows the commands that connect ran", func(t *testing.T) {
		t.Parallel()

		add := []string{"claude", "mcp", "add", "hirerelay"}
		connector := &fixedConnector{change: harness.Change{Commands: [][]string{add}}}

		out, err := runConnect(t, connector, "claude-code", false)
		if err != nil {
			t.Fatalf("run: %v", err)
		}

		requireLines(t, out, "Connected Claude Code with:", "  claude mcp add hirerelay", "new Claude Code session")
	})

	t.Run("a harness with the entry already is left as it is", func(t *testing.T) {
		t.Parallel()

		connector := &fixedConnector{change: harness.Change{Path: fileChange.Path, Unchanged: true}}

		out, err := runConnect(t, connector, "codex", false)
		if err != nil {
			t.Fatalf("run: %v", err)
		}

		requireLines(t, out, "Codex is connected already", fileChange.Path)
	})

	t.Run("a change of the skill names its file", func(t *testing.T) {
		t.Parallel()

		skillPath := "/Users/anna/.agents/skills/hirerelay/SKILL.md"
		change := harness.Change{Path: fileChange.Path, Unchanged: true, SkillPath: skillPath}
		connector := &fixedConnector{change: change}

		out, err := runConnect(t, connector, "codex", false)
		if err != nil {
			t.Fatalf("run: %v", err)
		}

		requireLines(t, out, "Codex is connected already", "Wrote the hirerelay skill to "+skillPath,
			"Start a new Codex session")
	})

	t.Run("a dry run tells where the skill would go", func(t *testing.T) {
		t.Parallel()

		change := fileChange
		change.SkillPath = "/Users/anna/.agents/skills/hirerelay/SKILL.md"

		out, err := runConnect(t, &fixedConnector{change: change}, "codex", true)
		if err != nil {
			t.Fatalf("run: %v", err)
		}

		requireLines(t, out, "would write the hirerelay skill to "+change.SkillPath, "Nothing changed.")
	})

	t.Run("Claude Desktop tells how to upload the skill", func(t *testing.T) {
		t.Parallel()

		zipPath := "/Users/anna/Downloads/hirerelay-skill.zip"
		change := harness.Change{Path: fileChange.Path, Unchanged: true, SkillPath: zipPath, SkillUnchanged: true}

		out, err := runConnect(t, &fixedConnector{change: change}, "claude-desktop", false)
		if err != nil {
			t.Fatalf("run: %v", err)
		}

		requireLines(t, out, "Claude Desktop is connected already", "Upload skill, and choose "+zipPath)
	})

	t.Run("an unknown harness names the valid ones", func(t *testing.T) {
		t.Parallel()

		_, err := runConnect(t, &fixedConnector{}, "vscode", false)
		if !errors.Is(err, harness.ErrUnknownHarness) || !strings.Contains(err.Error(), "claude-desktop") {
			t.Fatalf("err = %v, want ErrUnknownHarness with the valid names", err)
		}
	})

	t.Run("a binary from a temporary folder is refused before any change", func(t *testing.T) {
		t.Parallel()

		connector := &fixedConnector{}
		temporary := func() (harness.Server, error) { return harness.Server{}, harness.ErrTemporaryBinary }

		err := commands.NewConnectCommand(connector, temporary, &bytes.Buffer{}).Run(t.Context(), "codex", false)
		if !errors.Is(err, harness.ErrTemporaryBinary) || len(connector.dryRuns) != 0 {
			t.Fatalf("err = %v, connects = %d; want ErrTemporaryBinary and no connect", err, len(connector.dryRuns))
		}
	})
}
