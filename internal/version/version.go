// SPDX-License-Identifier: AGPL-3.0-only

// Package version gives the version of the hirerelay build.
package version

import "runtime/debug"

// Version is "dev" or the release version. The release build sets it with
// -ldflags "-X github.com/hirerelay/hirerelay/internal/version.Version=v1.2.3".
var Version = "dev"

// String returns the release version. For a `go install` build, it returns the
// module version. For a local build, it returns "dev" and the commit.
func String() string {
	if Version != "dev" {
		return Version
	}

	info, ok := debug.ReadBuildInfo()
	if !ok {
		return Version
	}

	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}

	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && len(setting.Value) >= 12 {
			return "dev+" + setting.Value[:12]
		}
	}

	return Version
}
