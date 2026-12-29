// SPDX-License-Identifier: AGPL-3.0-only

package render_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/render"
)

const cv = `# Олег Макаров

Nicosia, Cyprus | [mail@example.com](mailto:mail@example.com) | [example.com/in/name](https://example.com/in/name)

## Experience

### Company · Λευκωσία

**Senior Engineer** · 03.2024 – now

- Built an *authorization* system, reducing latency to **under 100 ms**
- Optimized “queries”

1. First
2. Second

---
`

func TestPDF(t *testing.T) {
	t.Parallel()

	t.Run("a CV in Latin, Greek and Cyrillic gives a PDF with the fonts embedded and the metadata", func(t *testing.T) {
		t.Parallel()

		data, err := render.PDF(cv, render.Metadata{Title: "Олег Макаров CV", Author: "Олег Макаров"})
		if err != nil {
			t.Fatalf("PDF: %v", err)
		}

		if !bytes.HasPrefix(data, []byte("%PDF-")) {
			t.Fatalf("PDF does not start with %%PDF-: %q", data[:min(len(data), 16)])
		}

		for _, want := range []string{"/FontFile2", "/ToUnicode", "/Producer (hirerelay)", "/URI"} {
			if !bytes.Contains(data, []byte(want)) {
				t.Errorf("PDF has no %s", want)
			}
		}

		if len(data) > 200_000 {
			t.Errorf("PDF has %d bytes; the fonts are not subset", len(data))
		}
	})

	t.Run("characters that the font does not have stop the export and the error names them", func(t *testing.T) {
		t.Parallel()

		_, err := render.PDF("# Name 🚀\n\nText in 中文", render.Metadata{})
		if !errors.Is(err, render.ErrMissingCharacters) {
			t.Fatalf("err = %v, want ErrMissingCharacters", err)
		}

		for _, want := range []string{"🚀 (U+1F680)", "中 (U+4E2D)", "文 (U+6587)"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not name %s", err, want)
			}
		}
	})

	t.Run("a text without content gives ErrEmpty", func(t *testing.T) {
		t.Parallel()

		if _, err := render.PDF(" \n<!-- a comment -->\n", render.Metadata{}); !errors.Is(err, render.ErrEmpty) {
			t.Fatalf("err = %v, want ErrEmpty", err)
		}
	})
}
