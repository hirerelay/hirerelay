// SPDX-License-Identifier: AGPL-3.0-only

package commands

import (
	"context"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/hirerelay/hirerelay/internal/harness"
)

// ConnectCommand adds hirerelay to the MCP servers of an AI harness. Without a harness it shows which harnesses have
// hirerelay. In a dry run it shows the change and changes nothing.
type ConnectCommand struct {
	connector HarnessConnector
	server    MCPServerFunc
	out       io.Writer
}

func NewConnectCommand(connector HarnessConnector, server MCPServerFunc, out io.Writer) *ConnectCommand {
	return &ConnectCommand{connector: connector, server: server, out: out}
}

func (c *ConnectCommand) Run(ctx context.Context, harnessName string, dryRun bool) error {
	server, err := c.server()
	if err != nil {
		return err
	}

	if harnessName == "" {
		return c.printStatuses(server)
	}

	name, err := harness.ParseName(harnessName)
	if err != nil {
		return err
	}

	change, err := c.connector.Connect(ctx, name, server, dryRun)
	if err != nil {
		return err
	}

	p := &printer{out: c.out}

	switch {
	case name == harness.Generic:
		p.printf("Add this entry to the MCP servers of your client:\n\n%s", change.Entry)
	case change.IsUnchanged():
		p.printf("%s is connected already%s.\n", name.Title(), where(change))
		printUploadHint(p, change)
	case dryRun:
		printDryRun(p, change)
	default:
		printChange(p, change)
	}

	return p.err
}

func (c *ConnectCommand) printStatuses(server harness.Server) error {
	table := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	rows := &printer{out: table}
	rows.printf("HARNESS\tSTATUS\tSKILL\tCONFIGURATION\n")

	for _, status := range c.connector.Statuses(server) {
		rows.printf("%s\t%s\t%s\t%s\n", status.Harness, stateText(status), skillText(status), status.Path)
	}

	if rows.err != nil {
		return rows.err
	}

	if err := table.Flush(); err != nil {
		return err
	}

	p := &printer{out: c.out}
	p.printf("\nConnect a harness with: hirerelay connect <harness>\n")
	p.printf("Print an entry for any other MCP client with: hirerelay connect generic\n")

	return p.err
}

func printChange(p *printer, change harness.Change) {
	switch {
	case len(change.Commands) > 0:
		p.printf("Connected %s with:\n", change.Harness.Title())
		printCommands(p, change.Commands)
	case change.Unchanged:
		p.printf("%s is connected already: %s has the hirerelay entry.\n", change.Harness.Title(), change.Path)
	default:
		p.printf("Connected %s: wrote the hirerelay entry to %s\n", change.Harness.Title(), change.Path)

		if change.Backup != "" {
			p.printf("The file before the change is in %s\n", change.Backup)
		}

		p.printf("\n%s\n", change.Entry)
	}

	if change.SkillPath != "" && !change.SkillUnchanged {
		p.printf("\nWrote the hirerelay skill to %s\n", change.SkillPath)
	}

	printUploadHint(p, change)
	p.printf("\n%s\n", reloadHint(change.Harness))
}

func printUploadHint(p *printer, change harness.Change) {
	if change.SkillPath == "" || !change.Harness.TakesSkillUpload() {
		return
	}

	p.printf("%s takes a skill only as an upload. To add the hirerelay skill, select Customize, then Skills, then "+
		"Add and Upload skill, and choose %s\n", change.Harness.Title(), change.SkillPath)
}

func printDryRun(p *printer, change harness.Change) {
	switch {
	case len(change.Commands) > 0:
		p.printf("Dry run: connect would run:\n")
		printCommands(p, change.Commands)
	case !change.Unchanged:
		p.printf("Dry run: connect would write this entry to %s\n", change.Path)

		if change.Backup != "" {
			p.printf("and copy the file before the change to %s\n", change.Backup)
		}

		p.printf("\n%s\n\n", change.Entry)
	}

	if change.SkillPath != "" && !change.SkillUnchanged {
		p.printf("Dry run: connect would write the hirerelay skill to %s\n\n", change.SkillPath)
	}

	p.printf("Nothing changed.\n")
}

func where(change harness.Change) string {
	if change.Path == "" {
		return ""
	}

	if change.SkillPath == "" {
		return ": " + change.Path + " has the hirerelay entry"
	}

	return ": " + change.Path + " has the hirerelay entry, and " + change.SkillPath + " has the hirerelay skill"
}

func printCommands(p *printer, commands [][]string) {
	for _, command := range commands {
		p.printf("  %s\n", strings.Join(command, " "))
	}
}

func stateText(status harness.Status) string {
	if status.Err != nil && status.State != harness.StateUnsupported {
		return "cannot read: " + singleLine(status.Err.Error())
	}

	switch status.State {
	case harness.StateConnected:
		return "connected"
	case harness.StateOutdated:
		return "connected to a different hirerelay; run connect again"
	case harness.StateNotConnected:
		return "not connected"
	case harness.StateNotInstalled:
		return "not installed"
	case harness.StateUnsupported:
		return "not available on this computer"
	}

	return string(status.State)
}

func skillText(status harness.Status) string {
	switch status.Skill {
	case harness.SkillCurrent:
		if status.Harness.TakesSkillUpload() {
			return "ZIP to upload"
		}

		return "installed"
	case harness.SkillOutdated:
		return "outdated; run connect again"
	case harness.SkillMissing:
		return "not installed"
	case harness.SkillFromServer:
		return "from the MCP server"
	case harness.SkillNone:
		return "-"
	}

	return string(status.Skill)
}

func reloadHint(name harness.Name) string {
	switch name {
	case harness.ClaudeDesktop:
		return "Quit Claude Desktop completely and open it again to load hirerelay."
	case harness.Codex:
		return "Start a new Codex session to load hirerelay."
	case harness.Gemini:
		return "Start a new Gemini CLI session to load hirerelay."
	case harness.Antigravity:
		return "Start a new Antigravity session to load hirerelay."
	case harness.ClaudeCode:
		return "Start a new Claude Code session to load hirerelay."
	case harness.Grok:
		return "Start a new Grok Build session to load hirerelay."
	case harness.Generic:
		return "Restart your MCP client to load hirerelay."
	}

	return ""
}
