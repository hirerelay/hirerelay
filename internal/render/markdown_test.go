// SPDX-License-Identifier: AGPL-3.0-only

package render

import (
	"reflect"
	"testing"
)

func TestBlocksOf(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		markdown string
		want     []block
	}{
		{
			name:     "headings deeper than level 3 become level 3",
			markdown: "# Name\n\n## Experience\n\n#### Company",
			want: []block{
				{kind: headingBlock, level: 1, spans: []span{{text: "Name"}}},
				{kind: headingBlock, level: 2, spans: []span{{text: "Experience"}}},
				{kind: headingBlock, level: 3, spans: []span{{text: "Company"}}},
			},
		},
		{
			name:     "a soft line break becomes a space and the styles nest",
			markdown: "Built **fast *and* safe**\nservices",
			want: []block{{kind: paragraphBlock, spans: []span{
				{text: "Built "},
				{text: "fast ", bold: true},
				{text: "and", bold: true, italic: true},
				{text: " safe", bold: true},
				{text: " services"},
			}}},
		},
		{
			name:     "a hard line break starts a new paragraph",
			markdown: "Nicosia  \n**Cyprus**\\\nEU",
			want: []block{
				{kind: paragraphBlock, spans: []span{{text: "Nicosia"}}},
				{kind: paragraphBlock, spans: []span{{text: "Cyprus", bold: true}}},
				{kind: paragraphBlock, spans: []span{{text: "EU"}}},
			},
		},
		{
			name:     "links keep only the web and mail addresses",
			markdown: "[site](https://example.com) [mail](mailto:a@example.com) [x](javascript:alert(1)) [file](a.pdf)",
			want: []block{{kind: paragraphBlock, spans: []span{
				{text: "site", link: "https://example.com"},
				{text: " "},
				{text: "mail", link: "mailto:a@example.com"},
				{text: " x file"},
			}}},
		},
		{
			name:     "an autolink keeps its address",
			markdown: "<https://example.com/in/name>",
			want: []block{{kind: paragraphBlock, spans: []span{
				{text: "https://example.com/in/name", link: "https://example.com/in/name"},
			}}},
		},
		{
			name:     "a list gives one block for each item, nested items go one level deeper",
			markdown: "- Go\n- SQL\n  - SQLite\n\n3. first\n4. second",
			want: []block{
				{kind: itemBlock, level: 1, marker: bullet, first: true, spans: []span{{text: "Go"}}},
				{kind: itemBlock, level: 1, marker: bullet, spans: []span{{text: "SQL"}}},
				{kind: itemBlock, level: 2, marker: bullet, first: true, last: true, spans: []span{{text: "SQLite"}}},
				{kind: itemBlock, level: 1, marker: "3.", first: true, spans: []span{{text: "first"}}},
				{kind: itemBlock, level: 1, marker: "4.", last: true, spans: []span{{text: "second"}}},
			},
		},
		{
			name:     "an image gives its alt text and raw HTML is dropped",
			markdown: "![photo of me](https://example.com/me.png) <b>bold</b>\n\n<div>block</div>",
			want: []block{{kind: paragraphBlock, spans: []span{
				{text: "photo of me bold"},
			}}},
		},
		{
			name:     "code becomes plain text and a quote gives its blocks",
			markdown: "Use `go test`\n\n```\nmake check\nmake fmt\n```\n\n> Quoted\n\n---",
			want: []block{
				{kind: paragraphBlock, spans: []span{{text: "Use go test"}}},
				{kind: paragraphBlock, spans: []span{{text: "make check"}}},
				{kind: paragraphBlock, spans: []span{{text: "make fmt"}}},
				{kind: paragraphBlock, spans: []span{{text: "Quoted"}}},
				{kind: ruleBlock},
			},
		},
		{
			name:     "control characters are removed",
			markdown: "Bad\u001b[31m text\u0007",
			want:     []block{{kind: paragraphBlock, spans: []span{{text: "Bad[31m text"}}}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := blocksOf(test.markdown); !reflect.DeepEqual(got, test.want) {
				t.Errorf("blocksOf(%q)\n got %+v\nwant %+v", test.markdown, got, test.want)
			}
		})
	}
}

func TestRowsOf(t *testing.T) {
	t.Parallel()

	heading := block{kind: headingBlock, level: 2}
	subheading := block{kind: headingBlock, level: 3}
	paragraph := block{kind: paragraphBlock}
	firstItem := block{kind: itemBlock, level: 1, first: true}
	item := block{kind: itemBlock, level: 1}
	rule := block{kind: ruleBlock}

	blocks := []block{heading, subheading, paragraph, firstItem, item, paragraph, paragraph, rule, heading}
	want := [][]block{
		{heading, subheading, paragraph, firstItem},
		{item},
		{paragraph},
		{paragraph},
		{rule},
		{heading},
	}

	if got := rowsOf(blocks); !reflect.DeepEqual(got, want) {
		t.Errorf("rowsOf\n got %+v\nwant %+v", got, want)
	}
}
