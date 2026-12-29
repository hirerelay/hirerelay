// SPDX-License-Identifier: AGPL-3.0-only

package mcp_test

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hirerelay/hirerelay/internal/guidance"
)

const skillURI = "skill://hirerelay/SKILL.md"

var toolNamePattern = regexp.MustCompile(`\b[a-z]+(?:_[a-z]+)+\b`)

type skillEntry struct {
	URI         string            `json:"uri"`
	Frontmatter map[string]string `json:"frontmatter"`
	Resources   []struct {
		URI    string `json:"uri"`
		Digest string `json:"digest"`
		Size   int    `json:"size"`
	} `json:"resources"`
}

type listSkillsParams struct {
	mcpsdk.ParamsBase
}

type listSkillsResult struct {
	mcpsdk.ResultBase
	ResultType string       `json:"resultType"`
	TTLMs      int          `json:"ttlMs"`
	CacheScope string       `json:"cacheScope"`
	Skills     []skillEntry `json:"skills"`
}

type getSkillParams struct {
	mcpsdk.ParamsBase
	URI string `json:"uri"`
}

type getSkillResult struct {
	mcpsdk.ResultBase
	ResultType string     `json:"resultType"`
	Skill      skillEntry `json:"skill"`
}

func addSkillMethods(t *testing.T, client *mcpsdk.Client) {
	t.Helper()

	if err := mcpsdk.AddSendingCustomMethod[*listSkillsParams, *listSkillsResult](client, "skills/list"); err != nil {
		t.Fatalf("add skills/list: %v", err)
	}

	if err := mcpsdk.AddSendingCustomMethod[*getSkillParams, *getSkillResult](client, "skills/get"); err != nil {
		t.Fatalf("add skills/get: %v", err)
	}
}

func TestServer_skill(t *testing.T) {
	t.Parallel()

	t.Run("declares the skills extension", func(t *testing.T) {
		t.Parallel()

		session, _ := connect(t)

		extensions := session.InitializeResult().Capabilities.Extensions
		if _, ok := extensions["io.modelcontextprotocol/skills"]; !ok {
			t.Fatalf("extensions = %v, want io.modelcontextprotocol/skills", extensions)
		}
	})

	t.Run("lists the skill with the digest and the size of its file", func(t *testing.T) {
		t.Parallel()

		session, _ := connect(t)

		result, err := mcpsdk.CallCustomMethod[*listSkillsParams, *listSkillsResult](
			t.Context(), session, "skills/list", &listSkillsParams{})
		if err != nil {
			t.Fatalf("skills/list: %v", err)
		}

		if result.ResultType != "complete" || result.TTLMs <= 0 || result.CacheScope != "public" {
			t.Errorf("result = %q, ttl %d, scope %q; want complete, a positive ttl and public",
				result.ResultType, result.TTLMs, result.CacheScope)
		}

		if len(result.Skills) != 1 {
			t.Fatalf("skills = %+v, want the hirerelay skill", result.Skills)
		}

		checkSkill(t, result.Skills[0])
	})

	t.Run("gets the skill by its uri", func(t *testing.T) {
		t.Parallel()

		session, _ := connect(t)

		result, err := mcpsdk.CallCustomMethod[*getSkillParams, *getSkillResult](
			t.Context(), session, "skills/get", &getSkillParams{URI: skillURI})
		if err != nil {
			t.Fatalf("skills/get: %v", err)
		}

		checkSkill(t, result.Skill)
	})

	t.Run("refuses an unknown skill", func(t *testing.T) {
		t.Parallel()

		session, _ := connect(t)

		_, err := mcpsdk.CallCustomMethod[*getSkillParams, *getSkillResult](
			t.Context(), session, "skills/get", &getSkillParams{URI: "skill://other/SKILL.md"})
		if err == nil || !strings.Contains(err.Error(), skillURI) {
			t.Fatalf("err = %v, want an error that names %s", err, skillURI)
		}
	})

	t.Run("reads SKILL.md as a resource", func(t *testing.T) {
		t.Parallel()

		session, _ := connect(t)

		result, err := session.ReadResource(t.Context(), &mcpsdk.ReadResourceParams{URI: skillURI})
		if err != nil {
			t.Fatalf("read %s: %v", skillURI, err)
		}

		if len(result.Contents) != 1 || result.Contents[0].Text != guidance.Skill() ||
			result.Contents[0].MIMEType != "text/markdown" {
			t.Fatalf("contents = %+v, want SKILL.md as text/markdown", result.Contents)
		}
	})
}

func checkSkill(t *testing.T, skill skillEntry) {
	t.Helper()

	digest := sha256.Sum256([]byte(guidance.Skill()))
	wantDigest := "sha256:" + hex.EncodeToString(digest[:])

	if skill.URI != skillURI || skill.Frontmatter["name"] != "hirerelay" {
		t.Errorf("skill = %s named %q, want %s named hirerelay", skill.URI, skill.Frontmatter["name"], skillURI)
	}

	if len(skill.Resources) != 1 || skill.Resources[0].URI != skillURI ||
		skill.Resources[0].Digest != wantDigest || skill.Resources[0].Size != len(guidance.Skill()) {
		t.Errorf("resources = %+v, want SKILL.md with digest %s", skill.Resources, wantDigest)
	}
}

func TestServer_prompts(t *testing.T) {
	t.Parallel()

	t.Run("lists the prompts", func(t *testing.T) {
		t.Parallel()

		session, _ := connect(t)

		result, err := session.ListPrompts(t.Context(), nil)
		if err != nil {
			t.Fatalf("list prompts: %v", err)
		}

		var names []string
		for _, prompt := range result.Prompts {
			names = append(names, prompt.Name)
		}

		want := "add_company,apply,daily_search,review_jobs,start,update_profile"
		if got := strings.Join(names, ","); got != want {
			t.Fatalf("prompts = %s, want %s", got, want)
		}
	})

	t.Run("gives the message of a prompt with its arguments", func(t *testing.T) {
		t.Parallel()

		session, _ := connect(t)

		result, err := session.GetPrompt(t.Context(), &mcpsdk.GetPromptParams{
			Name:      "add_company",
			Arguments: map[string]string{"company": "Acme"},
		})
		if err != nil {
			t.Fatalf("get add_company: %v", err)
		}

		if len(result.Messages) != 1 || result.Messages[0].Role != "user" {
			t.Fatalf("messages = %+v, want one user message", result.Messages)
		}

		content, ok := result.Messages[0].Content.(*mcpsdk.TextContent)
		if !ok || !strings.Contains(content.Text, `"Acme"`) {
			t.Fatalf("content = %+v, want a text that names Acme", result.Messages[0].Content)
		}
	})

	t.Run("refuses a prompt without a required argument", func(t *testing.T) {
		t.Parallel()

		session, _ := connect(t)

		_, err := session.GetPrompt(t.Context(), &mcpsdk.GetPromptParams{Name: "add_company"})
		if err == nil {
			t.Fatal("get add_company without company: err = nil, want an error")
		}
	})
}

func TestServer_guidanceNamesOnlyToolsThatExist(t *testing.T) {
	t.Parallel()

	session, _ := connect(t)

	tools, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}

	exists := make(map[string]bool)
	for _, tool := range tools.Tools {
		exists[tool.Name] = true
	}

	texts := []string{guidance.Instructions, guidance.Skill()}
	for _, prompt := range guidance.Prompts() {
		texts = append(texts, prompt.Text(map[string]string{"company": "Acme", "search": "backend", "job": "42"}))
	}

	for _, text := range texts {
		for _, name := range toolNamePattern.FindAllString(text, -1) {
			if !exists[name] {
				t.Errorf("guidance names the tool %q, which does not exist", name)
			}
		}
	}
}
