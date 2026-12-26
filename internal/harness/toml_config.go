// SPDX-License-Identifier: AGPL-3.0-only

package harness

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const tomlServersTable = "mcp_servers"

var errServersOutsideTables = errors.New(
	"the file sets " + tomlServersTable + " outside a [" + tomlServersTable + ".<name>] table")

var tomlHeaderPattern = regexp.MustCompile(`^\[\[?([A-Za-z0-9_\-."' \t]+)\]\]?\s*(#.*)?$`)

// setTOMLServer gives content with the table [mcp_servers.<name>] set to server. It replaces the old table of the
// server and its subtables in place, or adds the table at the end, and keeps every other line as it is.
func setTOMLServer(content []byte, name string, server Server) ([]byte, error) {
	lines := splitLines(content)

	start, end, err := tomlTableBounds(lines, name)
	if err != nil {
		return nil, err
	}

	table := tomlTable(name, server)

	if start < 0 {
		text := strings.TrimRight(strings.Join(lines, "\n"), "\n")
		if text != "" {
			text += "\n\n"
		}

		return []byte(text + strings.Join(table, "\n") + "\n"), nil
	}

	replaced := slices.Concat(lines[:start], table, lines[lastValueLine(lines, start, end)+1:])

	return []byte(strings.TrimRight(strings.Join(replaced, "\n"), "\n") + "\n"), nil
}

// tomlServer gives the command and args lines of [mcp_servers.<name>] without spaces and in sorted order, so that two
// tables that differ only in spaces or in the order of the keys compare equal.
func tomlServer(content []byte, name string) ([]string, bool, error) {
	lines := splitLines(content)

	start, end, err := tomlTableBounds(lines, name)
	if err != nil || start < 0 {
		return nil, false, err
	}

	var values []string

	for _, line := range lines[start+1 : end] {
		if tomlHeaderKey(line) != "" {
			break
		}

		compact := strings.Join(strings.Fields(line), "")
		if strings.HasPrefix(compact, "command=") || strings.HasPrefix(compact, "args=") {
			values = append(values, compact)
		}
	}

	slices.Sort(values)

	return values, true, nil
}

func tomlServerLines(server Server) []string {
	table := tomlTable("", server)

	values := make([]string, 0, len(table)-1)
	for _, line := range table[1:] {
		values = append(values, strings.Join(strings.Fields(line), ""))
	}

	slices.Sort(values)

	return values
}

func tomlTable(name string, server Server) []string {
	args := make([]string, len(server.Args))
	for i, arg := range server.Args {
		args[i] = tomlString(arg)
	}

	return []string{
		"[" + tomlServersTable + "." + name + "]",
		"command = " + tomlString(server.Command),
		"args = [" + strings.Join(args, ", ") + "]",
	}
}

// tomlTableBounds finds the lines of [mcp_servers.<name>] and its subtables: from start up to end, without end. start
// is -1 if the file has no such table. A line inside a multi-line string is never a header.
func tomlTableBounds(lines []string, name string) (start, end int, err error) {
	own := tomlServersTable + "." + name
	start, end = -1, len(lines)
	inString, beforeTables := false, true

	for i, line := range lines {
		if inString {
			inString = !strings.Contains(line, `"""`) && !strings.Contains(line, `'''`)
			continue
		}

		switch key := tomlHeaderKey(line); {
		case key == "":
			if beforeTables && isServersKey(line) {
				return 0, 0, errServersOutsideTables
			}
		case key == own || strings.HasPrefix(key, own+"."):
			beforeTables = false

			if start < 0 {
				start = i
			}
		default:
			beforeTables = false

			if start >= 0 && end == len(lines) {
				end = i
			}
		}

		inString = strings.Count(line, `"""`)%2 == 1 || strings.Count(line, `'''`)%2 == 1
	}

	return start, end, nil
}

// lastValueLine gives the last line of the table that is not empty and not a comment. The empty lines and the comments
// after it stay in the file, because they usually belong to the next table.
func lastValueLine(lines []string, start, end int) int {
	for i := end - 1; i > start; i-- {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			return i
		}
	}

	return start
}

// tomlHeaderKey gives the dotted key of a table header without spaces and quotes, or "" if the line is no header.
func tomlHeaderKey(line string) string {
	match := tomlHeaderPattern.FindStringSubmatch(strings.TrimSpace(line))
	if match == nil {
		return ""
	}

	return strings.NewReplacer(" ", "", "\t", "", `"`, "", "'", "").Replace(match[1])
}

func isServersKey(line string) bool {
	compact := strings.Join(strings.Fields(line), "")

	return strings.HasPrefix(compact, tomlServersTable+".") || strings.HasPrefix(compact, tomlServersTable+"=")
}

func splitLines(content []byte) []string {
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	if text == "" {
		return nil
	}

	return strings.Split(text, "\n")
}

// tomlString gives s as a TOML basic string. TOML has no \x escape, so control characters become \u escapes.
func tomlString(s string) string {
	var builder strings.Builder

	builder.WriteByte('"')

	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			builder.WriteByte('\\')
			builder.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&builder, `\u%04X`, r)
		default:
			builder.WriteRune(r)
		}
	}

	builder.WriteByte('"')

	return builder.String()
}
