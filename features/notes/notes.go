package notes

import (
	"errors"
	"fmt"
	"html"
	"html/template"
	"regexp"
	"strings"

	"github.com/rivo/uniseg"
)

const (
	// Bluesky's limits on the text of a post.
	maxGraphemes = 300
	maxBytes     = 3000
)

// Prepare normalises the text of a new note, and checks that it isn't empty
// and will fit in a Bluesky post. Errors are suitable to show to the author.
func Prepare(text string) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if text == "" {
		return "", errors.New("note text is required")
	}
	if n := uniseg.GraphemeClusterCount(text); n > maxGraphemes {
		return "", fmt.Errorf("note is %d characters long, the limit is %d", n, maxGraphemes)
	}
	if len(text) > maxBytes {
		return "", fmt.Errorf("note is %d bytes long, the limit is %d", len(text), maxBytes)
	}
	return text, nil
}

// Link is a URL found in a note's text, with its byte offsets in the text.
type Link struct {
	Start int
	End   int
	URL   string
}

var linkRegex = regexp.MustCompile(`https?://[^\s<>"]+`)

// Links finds the http(s) URLs in text, leaving out trailing punctuation that
// most likely belongs to the sentence rather than the URL.
func Links(text string) []Link {
	var links []Link
	for _, m := range linkRegex.FindAllStringIndex(text, -1) {
		end := m[1]
		for end > m[0] {
			last := text[end-1]
			if strings.IndexByte(".,;:!?'", last) >= 0 ||
				(last == ')' && strings.Count(text[m[0]:end], "(") < strings.Count(text[m[0]:end], ")")) {
				end--
				continue
			}
			break
		}
		if url := text[m[0]:end]; !strings.HasSuffix(url, "://") {
			links = append(links, Link{Start: m[0], End: end, URL: url})
		}
	}
	return links
}

var paragraphBreak = regexp.MustCompile(`\n[ \t]*\n`)

// Render gives a note's text as HTML: paragraphs split on blank lines, line
// breaks kept, and links made clickable.
func Render(text string) template.HTML {
	var b strings.Builder
	for _, para := range paragraphBreak.Split(text, -1) {
		para = strings.Trim(para, "\n")
		if para == "" {
			continue
		}

		b.WriteString("<p>")
		pos := 0
		for _, link := range Links(para) {
			b.WriteString(escapeLines(para[pos:link.Start]))
			fmt.Fprintf(&b, `<a href="%[1]s">%[1]s</a>`, html.EscapeString(link.URL))
			pos = link.End
		}
		b.WriteString(escapeLines(para[pos:]))
		b.WriteString("</p>")
	}
	return template.HTML(b.String())
}

func escapeLines(s string) string {
	return strings.ReplaceAll(html.EscapeString(s), "\n", "<br>\n")
}
