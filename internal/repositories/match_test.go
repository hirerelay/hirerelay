// SPDX-License-Identifier: AGPL-3.0-only

package repositories

import "testing"

func TestMatchExpression(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]string{
		"go developer":       `"go" "developer"`,
		"  go \t developer ": `"go" "developer"`,
		`say "hi"`:           `"say" """hi"""`,
		"title:go NEAR(x)":   `"title:go" "NEAR(x)"`,
		"   ":                "",
	} {
		if got := matchExpression(text); got != want {
			t.Errorf("matchExpression(%q) = %s, want %s", text, got, want)
		}
	}
}
