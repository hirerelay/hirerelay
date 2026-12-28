// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// bundleTime is the time of each file in a bundle. A fixed time makes the same binaries give the same bundle.
var bundleTime = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

// writeBundle writes a bundle: a ZIP with manifest.json, the license and the binary, which keeps its executable mode.
func writeBundle(path string, manifest manifest, target target, binary, license []byte) error {
	text, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the manifest: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("make the folder of %s: %w", path, err)
	}

	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	archive := zip.NewWriter(file)

	err = addFile(archive, "manifest.json", 0o644, append(text, '\n'))
	if err == nil {
		err = addFile(archive, "LICENSE", 0o644, license)
	}

	if err == nil {
		err = addFile(archive, manifest.Server.EntryPoint, 0o755, binary)
	}

	if err == nil {
		err = archive.Close()
	}

	if closeErr := file.Close(); err == nil {
		err = closeErr
	}

	if err != nil {
		return fmt.Errorf("write %s for %s-%s: %w", path, target.goos, target.goarch, err)
	}

	return nil
}

func addFile(archive *zip.Writer, name string, mode fs.FileMode, content []byte) error {
	header := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: bundleTime}
	header.SetMode(mode)

	writer, err := archive.CreateHeader(header)
	if err != nil {
		return err
	}

	_, err = writer.Write(content)

	return err
}
