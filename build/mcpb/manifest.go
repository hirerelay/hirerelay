// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"github.com/hirerelay/hirerelay/internal/tools"
)

const (
	manifestVersion = "0.3"
	projectURL      = "https://github.com/hirerelay/hirerelay"
	serverFolder    = "server"
)

const description = "Find jobs on the career pages of companies and on job sites, and track each application, " +
	"in a local database."

const longDescription = "hirerelay keeps your job search on your computer. It reads the career pages of the " +
	"companies that you follow (Greenhouse, Lever and Ashby) and remote job sites (Remotive, Remote OK, Jobicy, " +
	"Himalayas and the Hacker News \"Who is hiring?\" thread). It keeps the jobs that meet your saved searches and " +
	"records the status of each application. Claude does the thinking, so hirerelay needs no API key.\n\n" +
	"To teach Claude the job search steps, upload hirerelay-skill.zip from the release: select Customize, then " +
	"Skills, then Add and Upload skill."

type manifest struct {
	ManifestVersion  string        `json:"manifest_version"`
	Name             string        `json:"name"`
	DisplayName      string        `json:"display_name"`
	Version          string        `json:"version"`
	Description      string        `json:"description"`
	LongDescription  string        `json:"long_description"`
	Author           author        `json:"author"`
	Repository       repository    `json:"repository"`
	Homepage         string        `json:"homepage"`
	Support          string        `json:"support"`
	License          string        `json:"license"`
	Keywords         []string      `json:"keywords"`
	Server           server        `json:"server"`
	Tools            []tool        `json:"tools"`
	ToolsGenerated   bool          `json:"tools_generated"`
	PromptsGenerated bool          `json:"prompts_generated"`
	Compatibility    compatibility `json:"compatibility"`
}

type author struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type repository struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

type server struct {
	Type       string    `json:"type"`
	EntryPoint string    `json:"entry_point"`
	MCPConfig  mcpConfig `json:"mcp_config"`
}

type mcpConfig struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

type tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type compatibility struct {
	Platforms []string `json:"platforms"`
}

// manifestFor gives the manifest of the bundle for target. The bundle lists the tools of registry, and the server gives
// its prompts itself. Claude Desktop puts the folder of an installed bundle in ${__dirname}.
func manifestFor(version string, target target, registry []tools.Tool) manifest {
	entryPoint := serverFolder + "/" + target.binaryName()

	listed := make([]tool, len(registry))
	for i, registered := range registry {
		listed[i] = tool{Name: registered.Name, Description: registered.Description}
	}

	return manifest{
		ManifestVersion: manifestVersion,
		Name:            "hirerelay",
		DisplayName:     "hirerelay",
		Version:         version,
		Description:     description,
		LongDescription: longDescription,
		Author:          author{Name: "hirerelay", URL: projectURL},
		Repository:      repository{Type: "git", URL: projectURL + ".git"},
		Homepage:        projectURL,
		Support:         projectURL + "/issues",
		License:         "AGPL-3.0-only",
		Keywords:        []string{"jobs", "job search", "career", "applications", "local"},
		Server: server{
			Type:       "binary",
			EntryPoint: entryPoint,
			MCPConfig: mcpConfig{
				Command: "${__dirname}/" + entryPoint,
				Args:    []string{"mcp"},
				Env:     map[string]string{},
			},
		},
		Tools:            listed,
		PromptsGenerated: true,
		Compatibility:    compatibility{Platforms: []string{target.platform()}},
	}
}
