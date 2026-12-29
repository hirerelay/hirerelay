// SPDX-License-Identifier: AGPL-3.0-only

// Package render makes documents for the user from Markdown. It does no I/O: the fonts are part of the binary.
package render

import (
	"errors"
	"fmt"

	"github.com/gpdf-dev/gpdf"
	"github.com/gpdf-dev/gpdf/document"
	"github.com/gpdf-dev/gpdf/pdf"
	"github.com/gpdf-dev/gpdf/pdf/font"
	"github.com/gpdf-dev/gpdf/template"
)

const (
	producer   = "hirerelay"
	marginMM   = 18
	textSize   = 10
	lineHeight = 1.3
	blockGapPt = 4
	ruleGapPt  = 1
	ruleWidth  = 0.5
	ruleGray   = 0.7
	linkColor  = 0x1155CC
)

var (
	ErrEmpty             = errors.New("the text has no content to show")
	ErrMissingCharacters = errors.New("the font has no glyphs for these characters; remove them or write them in " +
		"Latin, Greek or Cyrillic letters")
)

var (
	headingSizes = map[int]float64{1: 20, 2: 13, 3: 11}
	headingGaps  = map[int]float64{1: 0, 2: 9, 3: 6}
)

type Metadata struct {
	Title  string
	Author string
}

// PDF lays out a Markdown text on A4 pages in one column, for a reader and for an ATS. The text stays extractable: the
// fonts are embedded with a map from glyphs to characters. A character that the fonts do not have gives
// ErrMissingCharacters, and a text without content gives ErrEmpty.
func PDF(markdown string, metadata Metadata) ([]byte, error) {
	blocks := blocksOf(markdown)
	if len(blocks) == 0 {
		return nil, ErrEmpty
	}

	parsed, err := faces()
	if err != nil {
		return nil, err
	}

	if missing := missingCharacters(blocks, parsed); len(missing) > 0 {
		return nil, missingCharactersError(missing)
	}

	doc := gpdf.NewDocument(
		gpdf.WithPageSize(gpdf.A4),
		gpdf.WithMargins(document.UniformEdges(document.Mm(marginMM))),
		gpdf.WithFont(family, regularFont),
		gpdf.WithFont(boldFamily, boldFont),
		gpdf.WithFont(italicFamily, italicFont),
		gpdf.WithDefaultFont(family, textSize),
		gpdf.WithMetadata(document.DocumentMetadata{
			Title:    metadata.Title,
			Author:   metadata.Author,
			Creator:  producer,
			Producer: producer,
		}),
	)

	page := doc.AddPage()
	for _, row := range rowsOf(blocks) {
		page.AutoRow(func(r *template.RowBuilder) {
			r.Col(gridWidth, func(c *template.ColBuilder) {
				for _, next := range row {
					addBlock(c, next, parsed[family])
				}
			})
		})
	}

	data, err := doc.Generate()
	if err != nil {
		return nil, fmt.Errorf("make the PDF: %w", err)
	}

	return data, nil
}

func addBlock(c *template.ColBuilder, next block, regular *font.TrueTypeFont) {
	switch next.kind {
	case headingBlock:
		if gap := headingGaps[next.level]; gap > 0 {
			c.Spacer(document.Pt(gap))
		}

		c.RichText(spansOf(next), withLineHeight, template.FontSize(headingSizes[next.level]))

		if next.level == 2 {
			c.Spacer(document.Pt(ruleGapPt))
			addRule(c)
			c.Spacer(document.Pt(blockGapPt))
		}
	case paragraphBlock:
		c.RichText(spansOf(next), withLineHeight)
		c.Spacer(document.Pt(blockGapPt))
	case itemBlock:
		addItem(c, next, regular)
	case ruleBlock:
		addRule(c)
		c.Spacer(document.Pt(blockGapPt))
	}
}

func addRule(c *template.ColBuilder) {
	c.Line(template.LineColor(pdf.Gray(ruleGray)), template.LineThickness(document.Pt(ruleWidth)))
}

// addItem puts the marker into the left padding of the item: the first line starts left by the width of the marker,
// so the next lines start under the text and not under the marker.
func addItem(c *template.ColBuilder, item block, regular *font.TrueTypeFont) {
	label := item.marker + markerGap
	width := textWidth(regular, label, textSize)
	indent := levelIndent(regular)*float64(item.level-1) + width

	content := func(c *template.ColBuilder) {
		withMarker := item
		withMarker.spans = append([]span{{text: label}}, item.spans...)
		c.RichText(spansOf(withMarker), withLineHeight, template.TextIndent(document.Pt(-width)))
	}

	c.Box(content, template.WithBoxPadding(document.Edges{Left: document.Pt(indent)}))

	if item.last {
		c.Spacer(document.Pt(blockGapPt))
	}
}

// levelIndent is the step of a nested list: the width of the wider marker, so a nested item starts near the text of
// the item above it.
func levelIndent(regular *font.TrueTypeFont) float64 {
	return max(textWidth(regular, bullet+markerGap, textSize), textWidth(regular, "0."+markerGap, textSize))
}

func spansOf(next block) func(rt *template.RichTextBuilder) {
	return func(rt *template.RichTextBuilder) {
		for _, part := range next.spans {
			rt.Span(part.text, spanOptions(styleOf(next, part))...)
		}
	}
}

// styleOf gives the style of a span in its block: the text of a heading is bold.
func styleOf(next block, part span) span {
	if next.kind == headingBlock {
		part.bold = true
	}

	return part
}

func spanOptions(part span) []template.TextOption {
	var options []template.TextOption
	if part.bold {
		options = append(options, template.Bold())
	}

	if part.italic {
		options = append(options, template.Italic())
	}

	if part.link != "" {
		options = append(options, template.WithTextLink(part.link), template.TextColor(pdf.RGBHex(linkColor)))
	}

	return options
}

func withLineHeight(style *document.Style) {
	style.LineHeight = lineHeight
}
