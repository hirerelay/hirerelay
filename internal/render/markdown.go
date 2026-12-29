// SPDX-License-Identifier: AGPL-3.0-only

package render

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

const (
	bullet         = "•"
	deepestHeading = 3
	firstListLevel = 1
	strongEmphasis = 2
)

var linkSchemes = []string{"http", "https", "mailto"}

type span struct {
	text    string
	bold    bool
	italic  bool
	link    string
	lineEnd bool
}

type blockKind int

const (
	headingBlock blockKind = iota
	paragraphBlock
	itemBlock
	ruleBlock
)

// block is one part of the layout: a heading, a paragraph, one item of a list or a rule. The level of a heading is 1
// to 3; the level of an item is its depth in nested lists, from 1. The first and the last item of a list are marked,
// because a gap or a row starts there.
type block struct {
	kind   blockKind
	level  int
	marker string
	first  bool
	last   bool
	spans  []span
}

type blockReader struct {
	source []byte
	blocks []block
}

// blocksOf reads the Markdown subset of a CV. Code, quotes and tables become plain text, an image gives its alt text,
// and HTML is dropped.
func blocksOf(markdown string) []block {
	source := []byte(markdown)
	reader := &blockReader{source: source}
	reader.readBlocks(goldmark.New().Parser().Parse(text.NewReader(source)))

	return reader.blocks
}

func (r *blockReader) readBlocks(parent ast.Node) {
	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		switch node := node.(type) {
		case *ast.Heading:
			r.add(block{kind: headingBlock, level: min(node.Level, deepestHeading), spans: r.spansOf(node, span{})})
		case *ast.Paragraph, *ast.TextBlock:
			r.addParagraphs(r.spansOf(node, span{}))
		case *ast.List:
			r.readList(node, firstListLevel)
		case *ast.ThematicBreak:
			r.blocks = append(r.blocks, block{kind: ruleBlock})
		case *ast.CodeBlock, *ast.FencedCodeBlock:
			r.readCodeLines(node)
		case *ast.Blockquote:
			r.readBlocks(node)
		}
	}
}

func (r *blockReader) readList(list *ast.List, level int) {
	before := len(r.blocks)
	number := list.Start
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		marker := bullet
		if list.IsOrdered() {
			marker = strconv.Itoa(number) + "."
			number++
		}

		itemBlock := block{kind: itemBlock, level: level, marker: marker, first: item == list.FirstChild()}

		var nested []*ast.List
		for child := item.FirstChild(); child != nil; child = child.NextSibling() {
			if childList, isList := child.(*ast.List); isList {
				nested = append(nested, childList)
				continue
			}

			if len(itemBlock.spans) > 0 {
				itemBlock.spans = append(itemBlock.spans, span{text: " "})
			}

			itemBlock.spans = append(itemBlock.spans, r.spansOf(child, span{})...)
		}

		r.add(itemBlock)

		for _, childList := range nested {
			r.readList(childList, level+1)
		}
	}

	if level == firstListLevel && len(r.blocks) > before {
		r.blocks[len(r.blocks)-1].last = true
	}
}

func (r *blockReader) readCodeLines(node ast.Node) {
	lines := node.Lines()
	for i := range lines.Len() {
		segment := lines.At(i)
		line := strings.TrimSpace(string(segment.Value(r.source)))
		r.add(block{kind: paragraphBlock, spans: []span{{text: line}}})
	}
}

// addParagraphs adds one paragraph for each line that ends with a hard line break, because the layout does not break
// a line of rich text inside.
func (r *blockReader) addParagraphs(spans []span) {
	start := 0
	for i, next := range spans {
		if next.lineEnd {
			r.add(block{kind: paragraphBlock, spans: spans[start : i+1]})
			start = i + 1
		}
	}

	r.add(block{kind: paragraphBlock, spans: spans[start:]})
}

func (r *blockReader) add(next block) {
	next.spans = cleanSpans(next.spans)
	if len(next.spans) == 0 {
		return
	}

	r.blocks = append(r.blocks, next)
}

func (r *blockReader) spansOf(parent ast.Node, style span) []span {
	var spans []span

	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		switch node := node.(type) {
		case *ast.Text:
			next := style
			next.text = string(node.Segment.Value(r.source))

			if node.SoftLineBreak() || node.HardLineBreak() {
				next.text += " "
			}

			next.lineEnd = node.HardLineBreak()

			spans = append(spans, next)
		case *ast.String:
			next := style
			next.text = string(node.Value)
			spans = append(spans, next)
		case *ast.CodeSpan, *ast.Image:
			spans = append(spans, r.spansOf(node, style)...)
		case *ast.Emphasis:
			inner := style
			if node.Level >= strongEmphasis {
				inner.bold = true
			} else {
				inner.italic = true
			}

			spans = append(spans, r.spansOf(node, inner)...)
		case *ast.Link:
			inner := style
			inner.link = linkOf(string(node.Destination))
			spans = append(spans, r.spansOf(node, inner)...)
		case *ast.AutoLink:
			next := style
			next.text = string(node.Label(r.source))
			next.link = linkOf(string(node.URL(r.source)))
			spans = append(spans, next)
		}
	}

	return spans
}

// linkOf gives the address if a reader of the PDF can open it safely, and an empty string for any other address.
func linkOf(address string) string {
	scheme, _, found := strings.Cut(address, ":")
	if !found {
		return ""
	}

	for _, allowed := range linkSchemes {
		if strings.EqualFold(scheme, allowed) {
			return address
		}
	}

	return ""
}

// cleanSpans removes the control characters, which a posting or a model can put into the text, the spaces at the start
// and at the end of the block, and the empty spans. It joins the next spans that have the same style. The line ends
// are only for addParagraphs, so it clears them.
func cleanSpans(spans []span) []span {
	var cleaned []span

	for _, next := range spans {
		next.lineEnd = false
		next.text = strings.Map(withoutControl, next.text)
		if len(cleaned) == 0 {
			next.text = strings.TrimLeftFunc(next.text, unicode.IsSpace)
		}

		switch {
		case next.text == "":
		case len(cleaned) > 0 && sameStyle(cleaned[len(cleaned)-1], next):
			cleaned[len(cleaned)-1].text += next.text
		default:
			cleaned = append(cleaned, next)
		}
	}

	for len(cleaned) > 0 {
		last := &cleaned[len(cleaned)-1]

		last.text = strings.TrimRightFunc(last.text, unicode.IsSpace)
		if last.text != "" {
			break
		}

		cleaned = cleaned[:len(cleaned)-1]
	}

	return cleaned
}

func sameStyle(a, b span) bool {
	return a.bold == b.bold && a.italic == b.italic && a.link == b.link
}

func withoutControl(r rune) rune {
	if r == '\t' {
		return ' '
	}

	if unicode.IsControl(r) {
		return -1
	}

	return r
}
