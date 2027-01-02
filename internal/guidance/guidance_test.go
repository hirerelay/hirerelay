// SPDX-License-Identifier: AGPL-3.0-only

package guidance_test

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/guidance"
)

var skillNamePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func TestSkill(t *testing.T) {
	t.Parallel()

	t.Run("has only the frontmatter fields that every harness accepts", func(t *testing.T) {
		t.Parallel()

		fields := slices.Sorted(maps.Keys(guidance.SkillFrontmatter()))
		if want := []string{"description", "name"}; !slices.Equal(fields, want) {
			t.Fatalf("frontmatter fields = %v, want %v", fields, want)
		}
	})

	t.Run("has a name that matches its folder", func(t *testing.T) {
		t.Parallel()

		name := guidance.SkillFrontmatter()["name"]
		if name != guidance.SkillName || len(name) > 64 || !skillNamePattern.MatchString(name) {
			t.Fatalf("name = %q, want %q with up to 64 lowercase letters, digits and hyphens", name, guidance.SkillName)
		}
	})

	t.Run("has a description that YAML reads as plain text", func(t *testing.T) {
		t.Parallel()

		description := guidance.SkillFrontmatter()["description"]
		if description == "" || len(description) > 1024 {
			t.Fatalf("description has %d bytes, want 1 to 1024", len(description))
		}

		if strings.Contains(description, ": ") || strings.Contains(description, " #") ||
			strings.ContainsAny(description[:1], `"'[]{}>|*&!%@`+"`") {
			t.Fatalf("description = %q, want a plain YAML value", description)
		}
	})

	t.Run("stays short enough to load at once", func(t *testing.T) {
		t.Parallel()

		if lines := strings.Count(guidance.Skill(), "\n"); lines > 500 {
			t.Fatalf("SKILL.md has %d lines, want up to 500", lines)
		}
	})
}

func TestPrompts(t *testing.T) {
	t.Parallel()

	t.Run("have unique names", func(t *testing.T) {
		t.Parallel()

		names := make(map[string]bool)
		for _, prompt := range guidance.Prompts() {
			if names[prompt.Name] {
				t.Errorf("prompt %q is listed twice", prompt.Name)
			}

			names[prompt.Name] = true
		}
	})

	t.Run("review_jobs reads only the jobs of the given saved search", func(t *testing.T) {
		t.Parallel()

		text := promptText(t, "review_jobs", map[string]string{"search": " backend "})
		if !strings.Contains(text, `search set to "backend"`) {
			t.Fatalf("text = %q, want the saved search", text)
		}
	})

	t.Run("review_jobs reads all new jobs without a saved search", func(t *testing.T) {
		t.Parallel()

		text := promptText(t, "review_jobs", nil)
		if strings.Contains(text, "search set to") {
			t.Fatalf("text = %q, want no saved search", text)
		}
	})

	t.Run("apply names the job, or starts from the shortlist without a job", func(t *testing.T) {
		t.Parallel()

		if text := promptText(t, "apply", map[string]string{"job": " 42 "}); !strings.Contains(text, `job "42"`) {
			t.Fatalf("text = %q, want the job", text)
		}

		if text := promptText(t, "apply", nil); !strings.Contains(text, "status shortlisted") {
			t.Fatalf("text = %q, want the shortlist", text)
		}
	})

	t.Run("apply saves the posting of a link before it writes the CV", func(t *testing.T) {
		t.Parallel()

		text := promptText(t, "apply", map[string]string{"job": "https://example.com/jobs/7"})
		if !strings.Contains(text, `"https://example.com/jobs/7"`) || !strings.Contains(text, "add_job") {
			t.Fatalf("text = %q, want the link and add_job", text)
		}
	})

	t.Run("apply keeps the CV to the facts of the user and shows what changed", func(t *testing.T) {
		t.Parallel()

		wants := []string{"Do not add a skill, experience or result", "what you changed against my profile"}
		for _, arguments := range []map[string]string{{"job": "42"}, nil} {
			text := promptText(t, "apply", arguments)
			for _, want := range wants {
				if !strings.Contains(text, want) {
					t.Errorf("text for %v = %q, want %q", arguments, text, want)
				}
			}
		}
	})

	t.Run("add_company names the company", func(t *testing.T) {
		t.Parallel()

		text := promptText(t, "add_company", map[string]string{"company": "Acme"})
		if !strings.Contains(text, `"Acme"`) {
			t.Fatalf("text = %q, want the company", text)
		}
	})
}

func promptText(t *testing.T, name string, arguments map[string]string) string {
	t.Helper()

	for _, prompt := range guidance.Prompts() {
		if prompt.Name == name {
			return prompt.Text(arguments)
		}
	}

	t.Fatalf("no prompt %q", name)

	return ""
}
