// SPDX-License-Identifier: Apache-2.0

// Package htmltext makes plain text from the HTML of a job posting.
package htmltext

import (
	"html"
	"strings"
	"unicode"
)

var blockTags = map[string]bool{
	"p": true, "div": true, "br": true, "hr": true, "ul": true, "ol": true, "table": true, "tr": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"section": true, "article": true, "header": true, "footer": true, "blockquote": true, "pre": true,
}

var skippedTags = map[string]bool{"script": true, "style": true, "head": true, "template": true}

// PlainText removes the tags and decodes the entities. Block tags become line breaks, and list items become lines that
// start with "- ". A paragraph in a list item stays on the line of the item. PlainText removes scripts and styles with
// their content.
func PlainText(document string) string {
	var text strings.Builder

	skipping := ""
	atItemStart := false

	for document != "" {
		start := strings.IndexByte(document, '<')
		if start < 0 {
			start = len(document)
		}

		if segment := document[:start]; skipping == "" {
			writeCollapsed(&text, segment)
			atItemStart = atItemStart && strings.TrimSpace(segment) == ""
		}

		document = document[start:]

		end := strings.IndexByte(document, '>')
		if end < 0 {
			break
		}

		name, closing := tagName(document[1:end])
		document = document[end+1:]

		switch {
		case skipping != "":
			if closing && name == skipping {
				skipping = ""
			}
		case skippedTags[name] && !closing:
			skipping = name
		case name == "li" && !closing:
			startItem(&text)

			atItemStart = true
		case blockTags[name] && !atItemStart:
			text.WriteString("\n")
		}
	}

	return tidy(html.UnescapeString(text.String()))
}

func startItem(text *strings.Builder) {
	written := strings.TrimRight(text.String(), " ")
	if written != "" && !strings.HasSuffix(written, "\n") {
		text.WriteString("\n")
	}

	text.WriteString("- ")
}

func tagName(tag string) (string, bool) {
	closing := strings.HasPrefix(tag, "/")
	tag = strings.TrimPrefix(tag, "/")

	isNameEnd := func(r rune) bool { return unicode.IsSpace(r) || r == '/' }
	if end := strings.IndexFunc(tag, isNameEnd); end >= 0 {
		tag = tag[:end]
	}

	return strings.ToLower(tag), closing
}

func writeCollapsed(text *strings.Builder, segment string) {
	inSpace := false

	for _, r := range segment {
		if unicode.IsSpace(r) {
			if !inSpace {
				text.WriteByte(' ')
			}

			inSpace = true

			continue
		}

		text.WriteRune(r)

		inSpace = false
	}
}

func tidy(text string) string {
	text = strings.ReplaceAll(text, "\u00a0", " ")

	var lines []string

	previousEmpty := true

	for line := range strings.SplitSeq(text, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" && previousEmpty {
			continue
		}

		lines = append(lines, line)
		previousEmpty = line == ""
	}

	return strings.TrimSpace(strings.Join(lines, "\n"))
}
