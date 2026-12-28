// SPDX-License-Identifier: AGPL-3.0-only

package harness

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io/fs"
	"time"
)

// SkillState tells if a harness has the current hirerelay skill. SkillFromServer means that the harness gets the skill
// from the MCP server, and SkillNone that the harness needs no file of the skill.
type SkillState string

const (
	SkillNone       SkillState = "none"
	SkillCurrent    SkillState = "current"
	SkillOutdated   SkillState = "outdated"
	SkillMissing    SkillState = "missing"
	SkillFromServer SkillState = "from-server"
)

// Skill is the Agent Skill that Connect writes for a harness, in a folder named after the skill.
type Skill struct {
	Name    string
	Content []byte
}

// archiveTime is the time of each file in the ZIP of the skill. A fixed time makes the same skill give the same bytes,
// so that Connect can tell that the ZIP is current.
var archiveTime = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

func skillContent(name Name, skill Skill) ([]byte, error) {
	if name.TakesSkillUpload() {
		return SkillArchive(skill)
	}

	return skill.Content, nil
}

// SkillArchive gives a ZIP with the folder of the skill at its top level, as an upload of a skill needs. The files are
// stored without compression, so that the bytes do not depend on the version of the compressor.
func SkillArchive(skill Skill) ([]byte, error) {
	var buffer bytes.Buffer

	archive := zip.NewWriter(&buffer)

	folder := &zip.FileHeader{Name: skill.Name + "/", Method: zip.Store, Modified: archiveTime}
	folder.SetMode(fs.ModeDir | 0o755)

	if _, err := archive.CreateHeader(folder); err != nil {
		return nil, fmt.Errorf("make the ZIP of the skill: %w", err)
	}

	file := &zip.FileHeader{Name: skill.Name + "/SKILL.md", Method: zip.Store, Modified: archiveTime}
	file.SetMode(0o644)

	writer, err := archive.CreateHeader(file)
	if err == nil {
		_, err = writer.Write(skill.Content)
	}

	if err == nil {
		err = archive.Close()
	}

	if err != nil {
		return nil, fmt.Errorf("make the ZIP of the skill: %w", err)
	}

	return buffer.Bytes(), nil
}
