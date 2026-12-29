// SPDX-License-Identifier: AGPL-3.0-only

package render

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/gpdf-dev/gpdf/pdf/font"
)

const (
	family       = "NotoSans"
	boldFamily   = family + "-Bold"
	italicFamily = family + "-Italic"
	missingGlyph = 0
)

var (
	//go:embed fonts/NotoSans-Regular.ttf
	regularFont []byte
	//go:embed fonts/NotoSans-Bold.ttf
	boldFont []byte
	//go:embed fonts/NotoSans-Italic.ttf
	italicFont []byte
)

// faces are the parsed fonts by family. The parse runs once, and the fonts are only read after it, so the renders can
// run at the same time.
var faces = sync.OnceValues(func() (map[string]*font.TrueTypeFont, error) {
	parsed := make(map[string]*font.TrueTypeFont, len(fontFiles))
	for name, data := range fontFiles {
		face, err := font.ParseTrueType(data)
		if err != nil {
			return nil, fmt.Errorf("font %s: %w", name, err)
		}

		parsed[name] = face
	}

	return parsed, nil
})

var fontFiles = map[string][]byte{family: regularFont, boldFamily: boldFont, italicFamily: italicFont}

func familyOf(next span) string {
	switch {
	case next.bold:
		return boldFamily
	case next.italic:
		return italicFamily
	default:
		return family
	}
}

// missingCharacters gives the characters of the blocks that their font does not have, each once, in the order of the
// text.
func missingCharacters(blocks []block, parsed map[string]*font.TrueTypeFont) []rune {
	var missing []rune

	check := func(text, name string) {
		for _, r := range text {
			if unicode.IsSpace(r) || slices.Contains(missing, r) {
				continue
			}

			if parsed[name].GlyphID(r) == missingGlyph {
				missing = append(missing, r)
			}
		}
	}

	for _, next := range blocks {
		check(next.marker, family)

		for _, part := range next.spans {
			check(part.text, familyOf(styleOf(next, part)))
		}
	}

	return missing
}

func missingCharactersError(missing []rune) error {
	names := make([]string, len(missing))
	for i, r := range missing {
		names[i] = fmt.Sprintf("%c (U+%04X)", r, r)
	}

	return fmt.Errorf("%w: %s", ErrMissingCharacters, strings.Join(names, ", "))
}
