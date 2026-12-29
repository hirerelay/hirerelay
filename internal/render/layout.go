// SPDX-License-Identifier: AGPL-3.0-only

package render

import "github.com/gpdf-dev/gpdf/pdf/font"

const (
	gridWidth = 12
	markerGap = "\u00a0\u00a0\u00a0"
)

// textWidth gives the width of a text in points, as the layout measures it: the sum of the glyph advances, without
// kerning.
func textWidth(face *font.TrueTypeFont, text string, size float64) float64 {
	units := 0
	for _, r := range text {
		advance, _ := face.GlyphWidth(r)
		units += advance
	}

	return float64(units) / float64(face.Metrics().UnitsPerEm) * size
}

// rowsOf groups the blocks into rows. A row does not break across pages, so a heading stays with the next block, and
// a paragraph stays with the first item of the list after it.
func rowsOf(blocks []block) [][]block {
	var (
		rows [][]block
		row  []block
	)

	for i, next := range blocks {
		row = append(row, next)
		if i+1 < len(blocks) && keepsWithNext(next, blocks[i+1]) {
			continue
		}

		rows = append(rows, row)
		row = nil
	}

	return rows
}

func keepsWithNext(current, next block) bool {
	switch current.kind {
	case headingBlock:
		return true
	case paragraphBlock:
		return next.kind == itemBlock && next.first
	case itemBlock, ruleBlock:
		return false
	}

	return false
}
