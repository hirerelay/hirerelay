// SPDX-License-Identifier: AGPL-3.0-only

package repositories

import "strings"

// matchExpression makes an FTS5 query from text that a person or a model wrote. Each word becomes a quoted string, so
// FTS5 operators and column filters in the text are only words. A job matches when it has all the words.
func matchExpression(text string) string {
	words := strings.Fields(text)
	for i, word := range words {
		words[i] = `"` + strings.ReplaceAll(word, `"`, `""`) + `"`
	}

	return strings.Join(words, " ")
}
