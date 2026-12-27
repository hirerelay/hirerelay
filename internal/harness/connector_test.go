// SPDX-License-Identifier: AGPL-3.0-only

package harness

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// fakeClaude records the commands that the connector runs instead of the claude program.
type fakeClaude struct {
	commands [][]string
	err      error
}

func (f *fakeClaude) run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.commands = append(f.commands, append([]string{name}, args...))
	return nil, f.err
}

type connectorFixture struct {
	environment Environment
	connector   *Connector
	claude      *fakeClaude
}

func newConnectorFixture(t *testing.T, goos string) connectorFixture {
	t.Helper()

	home := t.TempDir()
	environment := Environment{GOOS: goos, Home: home, AppData: filepath.Join(home, "AppData")}
	claude := &fakeClaude{}
	findClaude := func(string) (string, error) { return "/usr/local/bin/claude", nil }

	return connectorFixture{
		environment: environment,
		connector:   NewConnector(environment, testSkill, claude.run, findClaude),
		claude:      claude,
	}
}

// install makes the folder of the harness configuration and, if content is not empty, the configuration file.
func (f connectorFixture) install(t *testing.T, name Name, content string) string {
	t.Helper()

	path, err := f.environment.ConfigPath(name)
	if err != nil {
		t.Fatalf("config path of %s: %v", name, err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("make the folder of %s: %v", name, err)
	}

	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write the configuration of %s: %v", name, err)
		}
	}

	return path
}

func (f connectorFixture) connect(t *testing.T, name Name, dryRun bool) Change {
	t.Helper()

	change, err := f.connector.Connect(t.Context(), name, testServer, dryRun)
	if err != nil {
		t.Fatalf("connect %s: %v", name, err)
	}

	return change
}

var testSkill = Skill{Name: "hirerelay", Content: []byte("---\nname: hirerelay\n---\n")}

func readFile(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return string(content)
}

func TestConnector_Connect(t *testing.T) {
	t.Parallel()

	t.Run("adds hirerelay to a new Codex configuration that only the owner can read", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		path := f.install(t, Codex, "")

		change := f.connect(t, Codex, false)
		if change.Backup != "" || change.Unchanged || change.Path != path {
			t.Fatalf("change = %+v", change)
		}

		if got := readFile(t, path); !strings.Contains(got, "[mcp_servers.hirerelay]") {
			t.Fatalf("config.toml =\n%s", got)
		}

		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat: %v", err)
		}

		if perm := info.Mode().Perm(); runtime.GOOS != "windows" && perm != 0o600 {
			t.Errorf("permissions = %o, want 600", perm)
		}
	})

	t.Run("keeps the rest of the file and backs up the old file", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		old := `{"theme": "dark", "mcpServers": {"web": {"command": "npx"}}}`
		path := f.install(t, Gemini, old)

		change := f.connect(t, Gemini, false)

		if change.Backup != path+backupSuffix || readFile(t, change.Backup) != old {
			t.Fatalf("backup %q does not hold the old file", change.Backup)
		}

		got := readFile(t, path)
		for _, want := range []string{`"theme": "dark"`, `"web"`, `"hirerelay"`} {
			if !strings.Contains(got, want) {
				t.Errorf("settings.json has no %s:\n%s", want, got)
			}
		}
	})

	t.Run("a second connect changes nothing", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		path := f.install(t, ClaudeDesktop, "")
		f.connect(t, ClaudeDesktop, false)
		first := readFile(t, path)

		if change := f.connect(t, ClaudeDesktop, false); !change.Unchanged {
			t.Fatalf("change = %+v, want unchanged", change)
		}

		if readFile(t, path) != first {
			t.Fatal("the second connect changed the file")
		}
	})

	t.Run("replaces an outdated entry", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		old := `{"mcpServers": {"hirerelay": {"command": "/old/hirerelay", "args": ["mcp"]}}}`
		path := f.install(t, Antigravity, old)

		f.connect(t, Antigravity, false)

		if got := readFile(t, path); strings.Contains(got, "/old/") || !strings.Contains(got, testServer.Command) {
			t.Fatalf("mcp.json =\n%s", got)
		}
	})

	t.Run("a dry run changes nothing and tells what it would change", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		old := "model = \"gpt-5\"\n"
		path := f.install(t, Codex, old)

		change := f.connect(t, Codex, true)

		if readFile(t, path) != old {
			t.Fatal("the dry run changed the file")
		}

		if _, err := os.Stat(path + backupSuffix); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the dry run made a backup: %v", err)
		}

		if change.Backup != path+backupSuffix || !strings.Contains(change.Entry, "[mcp_servers.hirerelay]") {
			t.Fatalf("change = %+v", change)
		}
	})

	t.Run("a harness that is not installed is refused and gets no folder", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")

		_, err := f.connector.Connect(t.Context(), Grok, testServer, false)
		if !errors.Is(err, ErrNotInstalled) {
			t.Fatalf("err = %v, want ErrNotInstalled", err)
		}

		for _, folder := range []string{".grok", ".agents"} {
			if _, err := os.Stat(filepath.Join(f.environment.Home, folder)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("connect made the folder %s: %v", folder, err)
			}
		}
	})

	t.Run("a folder that connect cannot check is an error, not a missing harness", func(t *testing.T) {
		t.Parallel()

		if runtime.GOOS == "windows" {
			t.Skip("Windows does not take away the right to look into a folder with a file mode")
		}

		f := newConnectorFixture(t, "darwin")
		locked := filepath.Join(f.environment.Home, "locked")
		f.environment.CodexHome = filepath.Join(locked, "codex")
		f.connector = NewConnector(f.environment, testSkill, f.claude.run, f.connector.lookPath)

		if err := os.MkdirAll(f.environment.CodexHome, 0o700); err != nil {
			t.Fatalf("make the Codex folder: %v", err)
		}

		if err := os.Chmod(locked, 0o000); err != nil {
			t.Fatalf("lock the folder: %v", err)
		}

		t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

		_, err := f.connector.Connect(t.Context(), Codex, testServer, false)
		if err == nil || errors.Is(err, ErrNotInstalled) {
			t.Fatalf("err = %v, want the error of the folder check", err)
		}

		if status := f.connector.status(Codex, testServer); status.Err == nil || status.State != "" {
			t.Fatalf("status = %+v, want the error of the folder check", status)
		}
	})

	t.Run("a file that is not JSON is refused and stays as it is", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		old := "{ \"theme\": \"dark\", // a comment\n}"
		path := f.install(t, Gemini, old)

		_, err := f.connector.Connect(t.Context(), Gemini, testServer, false)
		if err == nil || !strings.Contains(err.Error(), "hirerelay connect generic") {
			t.Fatalf("err = %v, want a hint to print the entry", err)
		}

		if readFile(t, path) != old {
			t.Fatal("connect changed a file that it could not read")
		}
	})

	t.Run("a configuration file that is a link stays a link", func(t *testing.T) {
		t.Parallel()

		if runtime.GOOS == "windows" {
			t.Skip("symbolic links need extra rights on Windows")
		}

		f := newConnectorFixture(t, "darwin")
		link := f.install(t, Gemini, "")
		target := filepath.Join(f.environment.Home, "dotfiles", "settings.json")

		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			t.Fatalf("make the dotfiles folder: %v", err)
		}

		if err := os.WriteFile(target, []byte(`{"theme": "dark"}`), 0o600); err != nil {
			t.Fatalf("write the target: %v", err)
		}

		if err := os.Symlink(target, link); err != nil {
			t.Fatalf("make the link: %v", err)
		}

		f.connect(t, Gemini, false)

		info, err := os.Lstat(link)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("the configuration is no longer a link: %v", err)
		}

		if !strings.Contains(readFile(t, target), `"hirerelay"`) {
			t.Fatal("the target of the link has no hirerelay entry")
		}
	})

	t.Run("generic gives a complete entry and touches no file", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "linux")

		change := f.connect(t, Generic, false)
		if !strings.Contains(change.Entry, `"mcpServers"`) || change.Path != "" {
			t.Fatalf("change = %+v", change)
		}
	})
}

func TestConnector_ConnectClaudeCode(t *testing.T) {
	t.Parallel()

	add := slices.Concat([]string{"claude", "mcp", "add", "--scope", "user", ServerName, "--"},
		[]string{testServer.Command}, testServer.Args)

	t.Run("runs claude mcp add in the user scope", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		f.connect(t, ClaudeCode, false)

		if !slices.EqualFunc(f.claude.commands, [][]string{add}, slices.Equal) {
			t.Fatalf("commands = %q, want %q", f.claude.commands, add)
		}
	})

	t.Run("removes an outdated entry first", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		f.install(t, ClaudeCode, `{"mcpServers": {"hirerelay": {"type": "stdio", "command": "/old/hirerelay"}}}`)

		f.connect(t, ClaudeCode, false)

		remove := []string{"claude", "mcp", "remove", "--scope", "user", ServerName}
		if !slices.EqualFunc(f.claude.commands, [][]string{remove, add}, slices.Equal) {
			t.Fatalf("commands = %q", f.claude.commands)
		}
	})

	t.Run("runs nothing when the entry is current or in a dry run", func(t *testing.T) {
		t.Parallel()

		connected := newConnectorFixture(t, "darwin")
		const current = `{"type": "stdio", "command": "/opt/homebrew/bin/hirerelay", "args": ["mcp"]}`
		connected.install(t, ClaudeCode, `{"mcpServers": {"hirerelay": `+current+`}}`)

		if change := connected.connect(t, ClaudeCode, false); !change.Unchanged {
			t.Fatalf("change = %+v, want unchanged", change)
		}

		dryRun := newConnectorFixture(t, "darwin")
		if change := dryRun.connect(t, ClaudeCode, true); len(change.Commands) != 1 {
			t.Fatalf("dry run change = %+v, want the add command", change)
		}

		if len(connected.claude.commands)+len(dryRun.claude.commands) != 0 {
			t.Fatalf("commands = %q and %q, want none", connected.claude.commands, dryRun.claude.commands)
		}
	})

	t.Run("without the claude program it names the command to run", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		f.claude.err = exec.ErrNotFound

		_, err := f.connector.Connect(t.Context(), ClaudeCode, testServer, false)
		if !errors.Is(err, ErrNotInstalled) || !strings.Contains(err.Error(), "claude mcp add --scope user") {
			t.Fatalf("err = %v, want ErrNotInstalled with the command", err)
		}
	})
}

func TestConnector_Statuses(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	environment := Environment{GOOS: "linux", Home: home}
	f := connectorFixture{environment: environment}
	missingClaude := func(string) (string, error) { return "", exec.ErrNotFound }
	f.connector = NewConnector(environment, testSkill, (&fakeClaude{}).run, missingClaude)

	f.install(t, Codex, strings.Join(tomlTable(ServerName, testServer), "\n"))
	f.install(t, Gemini, `{"mcpServers": {"hirerelay": {"command": "/old/hirerelay", "args": ["mcp"]}}}`)
	f.install(t, ClaudeCode, `{"numStartups": 3}`)
	f.install(t, Grok, "")
	writeSkill(t, f.environment, Codex, "an old skill")

	type state struct {
		entry State
		skill SkillState
	}

	want := map[Name]state{
		ClaudeDesktop: {StateUnsupported, SkillNone},
		Codex:         {StateConnected, SkillOutdated},
		Gemini:        {StateOutdated, SkillOutdated},
		Antigravity:   {StateNotInstalled, SkillNone},
		ClaudeCode:    {StateNotConnected, SkillFromServer},
		Grok:          {StateNotConnected, SkillOutdated},
	}

	statuses := f.connector.Statuses(testServer)
	if len(statuses) != len(want) {
		t.Fatalf("statuses = %+v, want one for each harness but generic", statuses)
	}

	for _, status := range statuses {
		if got := (state{status.State, status.Skill}); got != want[status.Harness] {
			t.Errorf("%s: state = %+v (err %v), want %+v", status.Harness, got, status.Err, want[status.Harness])
		}
	}
}

func TestConnector_ConnectSkill(t *testing.T) {
	t.Parallel()

	t.Run("writes the skill to the skills folder that Codex shares with other harnesses", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		f.install(t, Codex, "")

		change := f.connect(t, Codex, false)

		want := filepath.Join(f.environment.Home, ".agents", "skills", testSkill.Name, "SKILL.md")
		if change.SkillPath != want || change.SkillUnchanged {
			t.Fatalf("change = %+v, want the skill written to %s", change, want)
		}

		if got := readFile(t, want); got != string(testSkill.Content) {
			t.Fatalf("SKILL.md = %q, want %q", got, testSkill.Content)
		}
	})

	t.Run("replaces an outdated skill and keeps a current entry", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		config := f.install(t, Codex, strings.Join(tomlTable(ServerName, testServer), "\n"))
		path := writeSkill(t, f.environment, Codex, "an old skill")

		change := f.connect(t, Codex, false)
		if !change.Unchanged || change.SkillUnchanged || change.IsUnchanged() {
			t.Fatalf("change = %+v, want a current entry and a new skill", change)
		}

		if got := readFile(t, path); got != string(testSkill.Content) {
			t.Fatalf("SKILL.md = %q, want the current skill", got)
		}

		for _, backup := range []string{config + backupSuffix, path + backupSuffix} {
			if _, err := os.Stat(backup); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("connect made the backup %s: %v", backup, err)
			}
		}
	})

	t.Run("changes nothing when the entry and the skill are current", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		f.install(t, Gemini, "")
		f.connect(t, Gemini, false)

		if change := f.connect(t, Gemini, false); !change.IsUnchanged() {
			t.Fatalf("change = %+v, want unchanged", change)
		}
	})

	t.Run("a dry run tells where the skill goes and writes nothing", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		f.install(t, Codex, "")

		change := f.connect(t, Codex, true)
		if change.SkillPath == "" || change.SkillUnchanged {
			t.Fatalf("change = %+v, want the path of the skill", change)
		}

		if _, err := os.Stat(change.SkillPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the dry run wrote the skill: %v", err)
		}
	})

	t.Run("connects Antigravity with its own skills folder", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		config := f.install(t, Antigravity, "")

		change := f.connect(t, Antigravity, false)

		entry := readFile(t, config)
		if !strings.Contains(entry, `"mcpServers"`) || !strings.Contains(entry, testServer.Command) {
			t.Fatalf("mcp_config.json =\n%s", entry)
		}

		want := filepath.Join(f.environment.Home, ".gemini", "config", "skills", testSkill.Name, "SKILL.md")
		if change.SkillPath != want || readFile(t, want) != string(testSkill.Content) {
			t.Fatalf("change = %+v, want the skill in %s", change, want)
		}
	})

	t.Run("connects Grok Build in the TOML file under GROK_HOME", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		f.environment.GrokHome = filepath.Join(f.environment.Home, "grok")
		f.connector = NewConnector(f.environment, testSkill, f.claude.run, f.connector.lookPath)
		config := f.install(t, Grok, "")

		f.connect(t, Grok, false)

		if got := readFile(t, config); !strings.Contains(got, "[mcp_servers.hirerelay]") {
			t.Fatalf("config.toml =\n%s", got)
		}
	})

	t.Run("writes a ZIP to upload for Claude Desktop, the same each time", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")
		f.install(t, ClaudeDesktop, "")

		change := f.connect(t, ClaudeDesktop, false)

		want := filepath.Join(f.environment.Home, "Downloads", testSkill.Name+"-skill.zip")
		if change.SkillPath != want {
			t.Fatalf("skill path = %q, want %q", change.SkillPath, want)
		}

		archive, err := zip.OpenReader(want)
		if err != nil {
			t.Fatalf("open the ZIP: %v", err)
		}
		t.Cleanup(func() { _ = archive.Close() })

		var names []string
		for _, file := range archive.File {
			names = append(names, file.Name)
		}

		if got := strings.Join(names, ","); got != "hirerelay/,hirerelay/SKILL.md" {
			t.Fatalf("ZIP files = %s, want the folder of the skill with SKILL.md", got)
		}

		if got := readZipFile(t, archive.File[1]); got != string(testSkill.Content) {
			t.Fatalf("SKILL.md in the ZIP = %q, want %q", got, testSkill.Content)
		}

		if change := f.connect(t, ClaudeDesktop, false); !change.IsUnchanged() {
			t.Fatalf("second change = %+v, want unchanged", change)
		}
	})

	t.Run("writes no skill for Claude Code, which gets it from the server", func(t *testing.T) {
		t.Parallel()

		f := newConnectorFixture(t, "darwin")

		if change := f.connect(t, ClaudeCode, false); change.SkillPath != "" {
			t.Fatalf("change = %+v, want no skill file", change)
		}
	})
}

func readZipFile(t *testing.T, file *zip.File) string {
	t.Helper()

	reader, err := file.Open()
	if err != nil {
		t.Fatalf("open %s: %v", file.Name, err)
	}
	defer func() { _ = reader.Close() }()

	content, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read %s: %v", file.Name, err)
	}

	return string(content)
}

func writeSkill(t *testing.T, environment Environment, name Name, content string) string {
	t.Helper()

	path, err := environment.SkillPath(name, testSkill.Name)
	if err != nil {
		t.Fatalf("skill path of %s: %v", name, err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("make the skills folder: %v", err)
	}

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write the skill: %v", err)
	}

	return path
}

func TestEnvironment_ConfigPath(t *testing.T) {
	t.Parallel()

	home := filepath.Join(string(filepath.Separator)+"home", "anna")

	tests := []struct {
		name        string
		environment Environment
		harness     Name
		want        string
	}{
		{"Claude Desktop on macOS", Environment{GOOS: "darwin", Home: home}, ClaudeDesktop,
			filepath.Join(home, "Library", "Application Support", "Claude", "claude_desktop_config.json")},
		{"Claude Desktop on Windows", Environment{GOOS: "windows", Home: home, AppData: filepath.Join(home, "AppData")},
			ClaudeDesktop, filepath.Join(home, "AppData", "Claude", "claude_desktop_config.json")},
		{"Codex with CODEX_HOME", Environment{Home: home, CodexHome: filepath.Join(home, "codex")}, Codex,
			filepath.Join(home, "codex", "config.toml")},
		{"Claude Code with CLAUDE_CONFIG_DIR", Environment{Home: home, ClaudeConfigDir: filepath.Join(home, "claude")},
			ClaudeCode, filepath.Join(home, "claude", ".claude.json")},
		{"Antigravity", Environment{Home: home}, Antigravity,
			filepath.Join(home, ".gemini", "config", "mcp_config.json")},
		{"Grok Build", Environment{Home: home}, Grok, filepath.Join(home, ".grok", "config.toml")},
		{"Grok Build with GROK_HOME", Environment{Home: home, GrokHome: filepath.Join(home, "grok")}, Grok,
			filepath.Join(home, "grok", "config.toml")},
	}

	for _, tt := range tests {
		if got, err := tt.environment.ConfigPath(tt.harness); err != nil || got != tt.want {
			t.Errorf("%s: path = %q, %v; want %q", tt.name, got, err, tt.want)
		}
	}

	if _, err := (Environment{GOOS: "linux", Home: home}).ConfigPath(ClaudeDesktop); !errors.Is(err, ErrUnsupported) {
		t.Errorf("Claude Desktop on Linux: err = %v, want ErrUnsupported", err)
	}
}

func TestEnvironment_SkillPath(t *testing.T) {
	t.Parallel()

	home := filepath.Join(string(filepath.Separator)+"home", "anna")
	environment := Environment{GOOS: "darwin", Home: home}
	shared := filepath.Join(home, ".agents", "skills", "hirerelay", "SKILL.md")

	want := map[Name]string{
		ClaudeDesktop: filepath.Join(home, "Downloads", "hirerelay-skill.zip"),
		Codex:         shared,
		Gemini:        shared,
		Antigravity:   filepath.Join(home, ".gemini", "config", "skills", "hirerelay", "SKILL.md"),
		ClaudeCode:    "",
		Grok:          shared,
		Generic:       "",
	}

	for _, name := range Names() {
		if got, err := environment.SkillPath(name, "hirerelay"); err != nil || got != want[name] {
			t.Errorf("%s: path = %q, %v; want %q", name, got, err, want[name])
		}
	}
}

func TestParseName(t *testing.T) {
	t.Parallel()

	if got, err := ParseName(" Claude-Desktop "); err != nil || got != ClaudeDesktop {
		t.Fatalf("ParseName = %q, %v", got, err)
	}

	_, err := ParseName("vscode")
	if !errors.Is(err, ErrUnknownHarness) || !strings.Contains(err.Error(), "claude-desktop, codex") {
		t.Fatalf("err = %v, want ErrUnknownHarness with the valid names", err)
	}
}

func TestServerFor(t *testing.T) {
	t.Parallel()

	root := string(filepath.Separator)
	installed := filepath.Join(root, "opt", "homebrew", "Cellar", "hirerelay", "0.1.0", "bin", "hirerelay")
	onPath := filepath.Join(root, "opt", "homebrew", "bin", "hirerelay")
	tempDir := filepath.Join(root, "tmp")
	same := func(string, string) bool { return true }
	different := func(string, string) bool { return false }
	defaultDB := filepath.Join(root, "data", "hirerelay.db")

	t.Run("takes the path on PATH when it leads to the same binary", func(t *testing.T) {
		t.Parallel()

		server, err := serverFor(installed, onPath, tempDir, same, defaultDB, defaultDB)
		if err != nil || server.Command != onPath || !slices.Equal(server.Args, []string{"mcp"}) {
			t.Fatalf("server = %+v, %v", server, err)
		}
	})

	t.Run("keeps the running binary when PATH has a different one", func(t *testing.T) {
		t.Parallel()

		server, err := serverFor(installed, onPath, tempDir, different, defaultDB, defaultDB)
		if err != nil || server.Command != installed {
			t.Fatalf("command = %q, %v; want %q", server.Command, err, installed)
		}
	})

	t.Run("adds the database only when it is not the default one", func(t *testing.T) {
		t.Parallel()

		other := filepath.Join(root, "work", "jobs.db")

		server, err := serverFor(installed, "", tempDir, same, other, defaultDB)
		if err != nil || !slices.Equal(server.Args, []string{"--db", other, "mcp"}) {
			t.Fatalf("server = %+v, %v", server, err)
		}
	})

	t.Run("refuses a binary in a temporary folder", func(t *testing.T) {
		t.Parallel()

		for _, executable := range []string{
			filepath.Join(tempDir, "hirerelay"),
			filepath.Join(root, "var", "folders", "go-build123", "exe", "hirerelay"),
		} {
			_, err := serverFor(executable, "", tempDir, same, defaultDB, defaultDB)
			if !errors.Is(err, ErrTemporaryBinary) {
				t.Errorf("%s: err = %v, want ErrTemporaryBinary", executable, err)
			}
		}
	})
}
