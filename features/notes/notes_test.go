package notes

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLinks(t *testing.T) {
	text := "See https://example.com/a_(b). Also (https://example.org/x) and héllo http://x.y/z?q=1!"
	links := Links(text)
	require.Len(t, links, 3)
	assert.Equal(t, "https://example.com/a_(b)", links[0].URL)
	assert.Equal(t, "https://example.org/x", links[1].URL)
	assert.Equal(t, "http://x.y/z?q=1", links[2].URL)
	for _, l := range links {
		assert.Equal(t, l.URL, text[l.Start:l.End])
	}
}

func TestRender(t *testing.T) {
	got := Render("a <b> https://example.com/?a=1&b=2\nline\n\npara")
	assert.Equal(
		t,
		`<p>a &lt;b&gt; <a href="https://example.com/?a=1&amp;b=2">https://example.com/?a=1&amp;b=2</a><br>`+
			"\n"+`line</p><p>para</p>`,
		string(got),
	)
}

func TestPrepare(t *testing.T) {
	text, err := Prepare("  hi\r\nthere \n")
	require.NoError(t, err)
	assert.Equal(t, "hi\nthere", text)

	_, err = Prepare(" \n ")
	require.Error(t, err)

	_, err = Prepare(strings.Repeat("👍🏽", 300))
	require.NoError(t, err)

	_, err = Prepare(strings.Repeat("a", 301))
	assert.Error(t, err)
}
