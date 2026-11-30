package mail

import (
	"strings"
	"testing"
)

// render renders md and fails the test on an error.
func render(t *testing.T, md string) string {
	t.Helper()
	h, err := renderHTML(md)
	if err != nil {
		t.Fatalf("renderHTML(%q): %v", md, err)
	}
	return h
}

// TestRenderHTMLDrawsWhatTheEditorWrites: bold, italics, both kinds of list, a link and a quote, the
// five things the app's editor writes, each become the element a mail client draws.
func TestRenderHTMLDrawsWhatTheEditorWrites(t *testing.T) {
	h := render(t, "Hi **Alice**, *thanks*.\n\n- one\n- two\n\n1. first\n2. second\n\n"+
		"[the menu](https://example.com/menu?a=1&b=2)\n\n> quoted\n\nBest,\nOliver")
	for _, want := range []string{
		"<strong>Alice</strong>",
		"<em>thanks</em>",
		"<ul>\n<li>one</li>\n<li>two</li>\n</ul>",
		"<ol>\n<li>first</li>\n<li>second</li>\n</ol>",
		`<a href="https://example.com/menu?a=1&amp;b=2">the menu</a>`,
		`<blockquote style="` + quoteStyle + `">`,
		"Best,<br>\nOliver", // a line break in a mail stays one
	} {
		if !strings.Contains(h, want) {
			t.Errorf("rendering lacks %q:\n%s", want, h)
		}
	}
	if !strings.HasPrefix(h, "<!DOCTYPE html>") || !strings.Contains(h, `<meta charset="utf-8">`) {
		t.Errorf("the part is not a UTF-8 HTML document:\n%s", h)
	}
}

// TestRenderHTMLEscapesRawHTML is the model-output case: whatever markup the body carries, inline or
// as a block, reaches the recipient as the text it is, never as an element.
func TestRenderHTMLEscapesRawHTML(t *testing.T) {
	for _, md := range []string{
		"<script>alert(1)</script>",
		"Hello <script>alert(1)</script> there",
		"<img src=x onerror=alert(1)>",
		"a <b onclick=\"x()\">bold</b> word",
		"<div>\n<iframe src=\"https://evil.example\"></iframe>\n</div>",
		"<!-- a comment -->",
		"<style>body{display:none}</style>",
	} {
		h := render(t, md)
		body := h[strings.Index(h, "<div style="):]
		for _, bad := range []string{"<script", "<img", "<b ", "<iframe", "<!--", "<style", "<div>"} {
			if strings.Contains(body, bad) {
				t.Errorf("%q rendered markup %q:\n%s", md, bad, body)
			}
		}
		if !strings.Contains(body, "&lt;") {
			t.Errorf("%q did not come out as escaped text:\n%s", md, body)
		}
	}
	if h := render(t, "Hello <script>alert(1)</script> there"); !strings.Contains(h, "Hello &lt;script&gt;alert(1)&lt;/script&gt; there") {
		t.Errorf("inline HTML is not shown as written:\n%s", h)
	}
}

// TestRenderHTMLDropsLinksOutsideTheWebAndMail: a link may go to http(s) or mailto. Anything else
// keeps its words and loses its destination, whichever way the Markdown wrote it.
func TestRenderHTMLDropsLinksOutsideTheWebAndMail(t *testing.T) {
	for _, md := range []string{
		"[click](javascript:alert(1))",
		"[click](JavaScript:alert(1))",
		"[click]( javascript:alert(1))",
		"[click](data:text/html;base64,PHNjcmlwdD4=)",
		"[click](vbscript:msgbox)",
		"[click](file:///etc/passwd)",
		"[click](/relative/path)",
		"[click](//evil.example/x)",
		"<javascript:alert(1)>",
		"![click](javascript:alert(1))",
		"[click][ref]\n\n[ref]: javascript:alert(1)",
	} {
		h := render(t, md)
		if strings.Contains(h, "<a ") || strings.Contains(strings.ToLower(h), "href") {
			t.Errorf("%q kept a link:\n%s", md, h)
		}
		if !strings.Contains(h, "click") && !strings.Contains(h, "javascript:alert(1)") {
			t.Errorf("%q lost its words:\n%s", md, h)
		}
	}
	for md, want := range map[string]string{
		"[mail me](mailto:ich@firma.de)": `<a href="mailto:ich@firma.de">mail me</a>`,
		"see https://example.com/x":      `<a href="https://example.com/x">https://example.com/x</a>`,
		"write to ich@firma.de":          `<a href="mailto:ich@firma.de">ich@firma.de</a>`,
		"<http://example.com>":           `<a href="http://example.com">http://example.com</a>`,
	} {
		if h := render(t, md); !strings.Contains(h, want) {
			t.Errorf("%q lacks %q:\n%s", md, want, h)
		}
	}
}

// TestRenderHTMLMakesAPictureALink: a remote picture in a mail is a fetch the recipient's client
// makes on opening it, so a picture is a link to it, never an <img>.
func TestRenderHTMLMakesAPictureALink(t *testing.T) {
	h := render(t, "![the plan](https://example.com/plan.png)\n\n![](https://example.com/bare.png)")
	if strings.Contains(h, "<img") {
		t.Fatalf("a picture became an image:\n%s", h)
	}
	for _, want := range []string{
		`<a href="https://example.com/plan.png">the plan</a>`,
		`<a href="https://example.com/bare.png">https://example.com/bare.png</a>`,
	} {
		if !strings.Contains(h, want) {
			t.Errorf("rendering lacks %q:\n%s", want, h)
		}
	}
}

// TestRenderedTextIsWhatTheReaderSees: the leak scanner reads the rendering as text, so a value split
// by markup in the Markdown comes back whole.
func TestRenderedTextIsWhatTheReaderSees(t *testing.T) {
	got, err := renderedText("das ist hunter2-**und**-*mehr* & <b>so</b>")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "hunter2-und-mehr & <b>so</b>") {
		t.Errorf("rendered text = %q", got)
	}
}
