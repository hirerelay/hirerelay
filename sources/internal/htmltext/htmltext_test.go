// SPDX-License-Identifier: Apache-2.0

package htmltext_test

import (
	"testing"

	"github.com/hirerelay/hirerelay/sources/internal/htmltext"
)

func TestPlainText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		document string
		want     string
	}{
		{
			name:     "paragraphs and headings are separated by an empty line",
			document: "<h2>About us</h2>\n<p>We build tools.</p><p>We hire.</p>",
			want:     "About us\n\nWe build tools.\n\nWe hire.",
		},
		{
			name:     "list items become lines that start with a dash",
			document: "<p>You have:</p><ul><li>Go</li><li>SQL</li></ul><p>Apply now.</p>",
			want:     "You have:\n\n- Go\n- SQL\n\nApply now.",
		},
		{
			name:     "a paragraph in a list item stays on the line of the item",
			document: `<ul style="a"><li><p style="b">Go</p></li><li><p><strong>SQL</strong> daily</p></li></ul>`,
			want:     "- Go\n- SQL daily",
		},
		{
			name:     "spaces between the tags of a list do not add empty lines",
			document: "<ul>\n<li>\n<p>Go</p>\n</li>\n<li><p>SQL</p></li>\n</ul>",
			want:     "- Go\n- SQL",
		},
		{
			name:     "inline tags keep the spaces around them",
			document: "<p>Go <strong>and</strong> <em>SQL</em>, daily</p>",
			want:     "Go and SQL, daily",
		},
		{
			name:     "line breaks in the source are spaces",
			document: "<p>One\n   long\tsentence</p>",
			want:     "One long sentence",
		},
		{
			name:     "a br tag is a line break",
			document: "<p>Limassol<br>Cyprus<br/>EU</p>",
			want:     "Limassol\nCyprus\nEU",
		},
		{
			name:     "entities are decoded after the tags are removed",
			document: "<p>R&amp;D &lt;script&gt; team&nbsp;lead</p>",
			want:     "R&D <script> team lead",
		},
		{
			name:     "scripts and styles are removed with their content",
			document: "<style>p { color: red }</style><p>Visible</p><script>alert(1)</script>",
			want:     "Visible",
		},
		{
			name:     "text without tags stays as it is",
			document: "Plain text",
			want:     "Plain text",
		},
		{
			name:     "an unclosed tag at the end is removed",
			document: "<p>Text</p><a href=",
			want:     "Text",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := htmltext.PlainText(tt.document); got != tt.want {
				t.Errorf("PlainText(%q)\n got: %q\nwant: %q", tt.document, got, tt.want)
			}
		})
	}
}
