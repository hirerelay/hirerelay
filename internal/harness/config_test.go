// SPDX-License-Identifier: AGPL-3.0-only

package harness

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

var testServer = Server{Command: "/opt/homebrew/bin/hirerelay", Args: []string{"mcp"}}

func TestSetJSONServer(t *testing.T) {
	t.Parallel()

	t.Run("an empty file gets the mcpServers object with the entry", func(t *testing.T) {
		t.Parallel()

		got, err := setJSONServer(nil, ServerName, testServer)
		if err != nil {
			t.Fatalf("set: %v", err)
		}

		want := `{
  "mcpServers": {
    "hirerelay": {
      "command": "/opt/homebrew/bin/hirerelay",
      "args": [
        "mcp"
      ]
    }
  }
}
`
		if string(got) != want {
			t.Fatalf("file =\n%s\nwant\n%s", got, want)
		}
	})

	t.Run("keeps the other keys, the other servers and their order", func(t *testing.T) {
		t.Parallel()

		const web = `{"command": "npx", "env": {"B": "2", "A": "1"}}`
		content := `{"zeta": 1, "mcpServers": {"web": ` + web + `}, "alpha": [true]}`

		got, err := setJSONServer([]byte(content), ServerName, testServer)
		if err != nil {
			t.Fatalf("set: %v", err)
		}

		order := []string{`"zeta"`, `"mcpServers"`, `"web"`, `"B"`, `"A"`, `"hirerelay"`, `"alpha"`}
		positions := make([]int, len(order))
		for i, key := range order {
			positions[i] = strings.Index(string(got), key)
		}

		if !slices.IsSorted(positions) || slices.Contains(positions, -1) {
			t.Fatalf("keys are missing or out of order: %v in\n%s", positions, got)
		}
	})

	t.Run("replaces the old entry of hirerelay and keeps one", func(t *testing.T) {
		t.Parallel()

		content := `{"mcpServers": {"hirerelay": {"command": "/old/hirerelay", "args": ["mcp"]}}}`

		got, err := setJSONServer([]byte(content), ServerName, testServer)
		if err != nil {
			t.Fatalf("set: %v", err)
		}

		if strings.Count(string(got), `"hirerelay"`) != 1 || strings.Contains(string(got), "/old/") {
			t.Fatalf("file =\n%s", got)
		}

		server, found, err := jsonServer(got, ServerName)
		if err != nil || !found || server.Command != testServer.Command {
			t.Fatalf("entry = %+v, %t, %v", server, found, err)
		}
	})

	t.Run("refuses a file that is not a JSON object", func(t *testing.T) {
		t.Parallel()

		for _, content := range []string{`[1, 2]`, `{"mcpServers": []}`, `{"a": 1} {"b": 2}`, `{"a": `} {
			if _, err := setJSONServer([]byte(content), ServerName, testServer); err == nil {
				t.Errorf("content %s: no error", content)
			}
		}
	})

	t.Run("the result is valid JSON for any key", func(t *testing.T) {
		t.Parallel()

		got, err := setJSONServer([]byte(`{"quote\"key": "line\nend"}`), ServerName, testServer)
		if err != nil {
			t.Fatalf("set: %v", err)
		}

		if !json.Valid(got) {
			t.Fatalf("invalid JSON:\n%s", got)
		}
	})
}

func TestJSONServer(t *testing.T) {
	t.Parallel()

	content := `{"mcpServers": {"hirerelay": {"command": "/bin/hirerelay", "args": ["mcp"], "env": {"X": "1"}}}}`

	server, found, err := jsonServer([]byte(content), ServerName)
	if err != nil || !found {
		t.Fatalf("found = %t, err = %v", found, err)
	}

	if server.Command != "/bin/hirerelay" || !slices.Equal(server.Args, []string{"mcp"}) {
		t.Fatalf("server = %+v", server)
	}

	if _, found, err := jsonServer([]byte(`{"other": 1}`), ServerName); err != nil || found {
		t.Fatalf("found = %v, err = %v; want no entry and no error in a file without mcpServers", found, err)
	}
}

func TestSetTOMLServer(t *testing.T) {
	t.Parallel()

	const table = "[mcp_servers.hirerelay]\ncommand = \"/opt/homebrew/bin/hirerelay\"\nargs = [\"mcp\"]\n"

	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "an empty file gets the table",
			content: "",
			want:    table,
		},
		{
			name:    "the table goes after the other settings with one empty line",
			content: "model = \"gpt-5\"\n\n[mcp_servers.web]\ncommand = \"npx\"",
			want:    "model = \"gpt-5\"\n\n[mcp_servers.web]\ncommand = \"npx\"\n\n" + table,
		},
		{
			name: "an old table and its env subtable are replaced in place",
			content: "model = \"gpt-5\"\n\n[mcp_servers.hirerelay]\ncommand = \"/old/hirerelay\"\n\n" +
				"[mcp_servers.hirerelay.env]\nHIRERELAY_VERBOSE = \"1\"\n\n" +
				"# web search\n[mcp_servers.web]\ncommand = \"npx\"\n",
			want: "model = \"gpt-5\"\n\n" + table + "\n# web search\n[mcp_servers.web]\ncommand = \"npx\"\n",
		},
		{
			name:    "a quoted header with spaces is the same table",
			content: "[ mcp_servers . \"hirerelay\" ]\ncommand = \"/old/hirerelay\"\n",
			want:    table,
		},
		{
			name:    "a header inside a multi-line string is text",
			content: "instructions = \"\"\"\n[mcp_servers.hirerelay]\n\"\"\"\n",
			want:    "instructions = \"\"\"\n[mcp_servers.hirerelay]\n\"\"\"\n\n" + table,
		},
		{
			name:    "Windows line ends are read",
			content: "model = \"gpt-5\"\r\n",
			want:    "model = \"gpt-5\"\n\n" + table,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := setTOMLServer([]byte(tt.content), ServerName, testServer)
			if err != nil {
				t.Fatalf("set: %v", err)
			}

			if string(got) != tt.want {
				t.Fatalf("file =\n%q\nwant\n%q", got, tt.want)
			}
		})
	}

	t.Run("refuses servers that the file sets outside their tables", func(t *testing.T) {
		t.Parallel()

		for _, content := range []string{
			"mcp_servers = { web = { command = \"npx\" } }\n",
			"mcp_servers.web.command = \"npx\"\n",
		} {
			_, err := setTOMLServer([]byte(content), ServerName, testServer)
			if !errors.Is(err, errServersOutsideTables) {
				t.Errorf("content %q: err = %v, want errServersOutsideTables", content, err)
			}
		}
	})
}

func TestTOMLServer(t *testing.T) {
	t.Parallel()

	content := "[mcp_servers.hirerelay]\nargs=[ \"mcp\" ]\ncommand   =  \"/opt/homebrew/bin/hirerelay\"\n\n" +
		"[mcp_servers.hirerelay.env]\nX = \"1\"\n"

	got, found, err := tomlServer([]byte(content), ServerName)
	if err != nil || !found {
		t.Fatalf("found = %t, err = %v", found, err)
	}

	if want := tomlServerLines(testServer); !slices.Equal(got, want) {
		t.Fatalf("lines = %q, want %q", got, want)
	}
}

func TestTOMLString(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		`/opt/homebrew/bin/hirerelay`:                  `"/opt/homebrew/bin/hirerelay"`,
		`C:\Users\Анна\hirerelay.exe`:                  `"C:\\Users\\Анна\\hirerelay.exe"`,
		"quote \" and tab \t and bell \a and DEL \x7f": `"quote \" and tab \u0009 and bell \u0007 and DEL \u007F"`,
	}

	for input, want := range tests {
		if got := tomlString(input); got != want {
			t.Errorf("tomlString(%q) = %s, want %s", input, got, want)
		}
	}
}
