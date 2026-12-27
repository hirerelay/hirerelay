// SPDX-License-Identifier: AGPL-3.0-only

package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hirerelay/hirerelay/internal/guidance"
)

// skillsExtension lets a client find the Agent Skill of the server and load it when the model needs it.
const skillsExtension = "io.modelcontextprotocol/skills"

const (
	skillMIMEType   = "text/markdown"
	skillCacheScope = "public"
	skillCacheTTL   = time.Hour
	completeResult  = "complete"
)

var skillURI = "skill://" + guidance.SkillName + "/SKILL.md"

type skillFile struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

type skillEntry struct {
	URI         string            `json:"uri"`
	Frontmatter map[string]string `json:"frontmatter"`
	Resources   []skillFile       `json:"resources"`
}

type listSkillsParams struct {
	mcpsdk.ParamsBase
	Cursor string `json:"cursor,omitempty"`
}

type listSkillsResult struct {
	mcpsdk.ResultBase
	mcpsdk.Cacheable
	ResultType string       `json:"resultType"`
	Skills     []skillEntry `json:"skills"`
}

type getSkillParams struct {
	mcpsdk.ParamsBase
	URI string `json:"uri"`
}

type getSkillResult struct {
	mcpsdk.ResultBase
	mcpsdk.Cacheable
	ResultType string     `json:"resultType"`
	Skill      skillEntry `json:"skill"`
}

// mustAddSkill serves the Agent Skill through the skills extension of MCP. It panics if the SDK refuses a method,
// because that is a mistake in the code, not in the data.
func mustAddSkill(server *mcpsdk.Server) {
	server.AddResource(&mcpsdk.Resource{
		URI:         skillURI,
		Name:        guidance.SkillName,
		Title:       "hirerelay skill",
		Description: guidance.SkillFrontmatter()["description"],
		MIMEType:    skillMIMEType,
		Size:        int64(len(guidance.Skill())),
	}, readSkill)

	listSkills := func(context.Context, *mcpsdk.ServerSession, *listSkillsParams) (*listSkillsResult, error) {
		skills := []skillEntry{skill()}
		return &listSkillsResult{Cacheable: skillCache(), ResultType: completeResult, Skills: skills}, nil
	}

	getSkill := func(_ context.Context, _ *mcpsdk.ServerSession, params *getSkillParams) (*getSkillResult, error) {
		if params.URI != skillURI {
			return nil, unknownSkillError(params.URI)
		}

		return &getSkillResult{Cacheable: skillCache(), ResultType: completeResult, Skill: skill()}, nil
	}

	if err := mcpsdk.AddReceivingCustomMethod(server, "skills/list", listSkills); err != nil {
		panic(err)
	}

	if err := mcpsdk.AddReceivingCustomMethod(server, "skills/get", getSkill); err != nil {
		panic(err)
	}
}

func readSkill(context.Context, *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
	content := &mcpsdk.ResourceContents{URI: skillURI, MIMEType: skillMIMEType, Text: guidance.Skill()}
	return &mcpsdk.ReadResourceResult{Cacheable: skillCache(), Contents: []*mcpsdk.ResourceContents{content}}, nil
}

func skill() skillEntry {
	text := guidance.Skill()
	digest := sha256.Sum256([]byte(text))
	file := skillFile{URI: skillURI, Digest: "sha256:" + hex.EncodeToString(digest[:]), Size: len(text)}

	return skillEntry{URI: skillURI, Frontmatter: guidance.SkillFrontmatter(), Resources: []skillFile{file}}
}

func skillCache() mcpsdk.Cacheable {
	return mcpsdk.Cacheable{TTLMs: int(skillCacheTTL.Milliseconds()), CacheScope: skillCacheScope}
}

func unknownSkillError(uri string) error {
	message := fmt.Sprintf("unknown skill %q; use %s", uri, skillURI)
	return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: message}
}
