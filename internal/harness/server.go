// SPDX-License-Identifier: AGPL-3.0-only

package harness

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var ErrTemporaryBinary = errors.New("this hirerelay runs from a temporary folder")

// CurrentServer gives the command that starts this hirerelay binary with its database. dbPath goes into the arguments
// only if it is not defaultDBPath.
func CurrentServer(dbPath, defaultDBPath string) (Server, error) {
	executable, err := os.Executable()
	if err != nil {
		return Server{}, fmt.Errorf("find this hirerelay: %w", err)
	}

	onPath, _ := exec.LookPath(ServerName)

	return serverFor(executable, onPath, os.TempDir(), isSameFile, dbPath, defaultDBPath)
}

// serverFor takes the path on PATH if it leads to the executable, because a package manager keeps that path when it
// updates the binary. It refuses a binary in a temporary folder, such as one from go run, because the folder goes away
// and the harness then cannot start hirerelay.
func serverFor(
	executable, onPath, tempDir string, isSame func(a, b string) bool, dbPath, defaultDBPath string,
) (Server, error) {
	command := executable
	if onPath != "" && isSame(onPath, executable) {
		command = onPath
	}

	if absolute, err := filepath.Abs(command); err == nil {
		command = absolute
	}

	if isInside(command, tempDir) || strings.Contains(command, "go-build") {
		return Server{}, fmt.Errorf("%w: %s; install or build hirerelay and run connect from that binary",
			ErrTemporaryBinary, command)
	}

	args := []string{"mcp"}
	if dbPath != defaultDBPath {
		args = []string{"--db", dbPath, "mcp"}
	}

	return Server{Command: command, Args: args}, nil
}

func isInside(path, dir string) bool {
	if dir == "" {
		return false
	}

	relative, err := filepath.Rel(filepath.Clean(dir), path)

	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func isSameFile(a, b string) bool {
	first, err := os.Stat(a)
	if err != nil {
		return false
	}

	second, err := os.Stat(b)

	return err == nil && os.SameFile(first, second)
}
