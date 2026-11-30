package mail

import (
	"bytes"
	"html"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
)

// This file turns a message's Markdown into the HTML part that goes out beside it. The Markdown is
// model output the owner approved; the HTML is derived from it here, by the daemon, every time and
// the same way, so what was approved is what is sent and nothing the model wrote reaches the HTML
// as markup. The app's preview renders the same Markdown with the same rules (mobile's
// shared/markdown.ts, renderOutgoing).

// markdown is the one converter, built once: goldmark is safe by default (no WithUnsafe, so raw
// HTML never passes through), and the renderers below narrow it further.
var markdown = goldmark.New(
	// Tables, ~~strikethrough~~ and bare links, as the app's renderer reads GitHub's Markdown. No
	// task lists: a checkbox is a form control, and a mail has no form.
	goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.Linkify),
	// A line break in a mail is a line break: "Best,\nOliver" stays two lines.
	goldmark.WithRendererOptions(gmhtml.WithHardWraps()),
	goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(mailNodes{}, 100))),
)

// The look of the HTML part: one column in the reader's system face, set inline because many mail
// clients drop a <style> element.
const (
	bodyStyle  = `font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:15px;line-height:1.5;color:#1f1f1f;max-width:640px`
	quoteStyle = `margin:0 0 1em;padding:0 0 0 12px;border-left:3px solid #c8c8c8;color:#555555`
)

// renderHTML renders a message's Markdown as the HTML document of its text/html part.
func renderHTML(md string) (string, error) {
	var b bytes.Buffer
	b.WriteString("<!DOCTYPE html>\r\n<html><head><meta charset=\"utf-8\"></head><body>\r\n")
	b.WriteString(`<div style="` + bodyStyle + "\">\r\n")
	if err := markdown.Convert([]byte(md), &b); err != nil {
		return "", err
	}
	b.WriteString("</div>\r\n</body></html>\r\n")
	return b.String(), nil
}

// markupTag matches an element's tag in HTML this file wrote. Every "<" of the message's own text is
// escaped there, so a match is always markup.
var markupTag = regexp.MustCompile(`<[^>]*>`)

// renderedText is what a reader of the HTML part sees, as text: the leak scanner reads it beside the
// Markdown, because "hunter2-**und**-mehr" is not the stored value but shows as it.
func renderedText(md string) (string, error) {
	h, err := renderHTML(md)
	if err != nil {
		return "", err
	}
	return html.UnescapeString(markupTag.ReplaceAllString(h, "")), nil
}

// allowedLink reports whether a destination may be a link in a mail: the web and an address. A
// relative link has nothing to be relative to in a mail, and every other scheme (javascript:, data:,
// file:, a custom app's) is not a place a recipient should be sent from a household's mail.
func allowedLink(dest []byte) bool {
	d := strings.ToLower(strings.TrimSpace(string(dest)))
	return strings.HasPrefix(d, "https://") || strings.HasPrefix(d, "http://") || strings.HasPrefix(d, "mailto:")
}

// mailNodes renders what goldmark's own renderer would render too permissively for a mail: raw HTML
// as the text it is, links only to the web or an address, a picture as a link to it (a remote image
// in a mail is a fetch the recipient's client makes when it opens it), a quote with a rule beside it.
type mailNodes struct{}

func (mailNodes) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindRawHTML, renderRawHTML)
	reg.Register(ast.KindHTMLBlock, renderHTMLBlock)
	reg.Register(ast.KindLink, renderLink)
	reg.Register(ast.KindAutoLink, renderAutoLink)
	reg.Register(ast.KindImage, renderImage)
	reg.Register(ast.KindBlockquote, renderBlockquote)
}

// renderRawHTML writes inline HTML ("<b>", "<script>") escaped: the reader sees what was typed.
func renderRawHTML(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		segs := node.(*ast.RawHTML).Segments
		for i := range segs.Len() {
			seg := segs.At(i)
			_, _ = w.Write(util.EscapeHTML(seg.Value(source)))
		}
	}
	return ast.WalkSkipChildren, nil
}

// renderHTMLBlock writes a block of HTML as a paragraph of its text, escaped, its lines kept.
func renderHTMLBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.HTMLBlock)
	var text []byte
	for i := range n.Lines().Len() {
		line := n.Lines().At(i)
		text = append(text, line.Value(source)...)
	}
	if n.HasClosure() {
		text = append(text, n.ClosureLine.Value(source)...)
	}
	lines := strings.Split(strings.TrimRight(string(text), "\r\n"), "\n")
	_, _ = w.WriteString("<p>")
	for i, l := range lines {
		if i > 0 {
			_, _ = w.WriteString("<br>\n")
		}
		_, _ = w.Write(util.EscapeHTML([]byte(strings.TrimRight(l, "\r"))))
	}
	_, _ = w.WriteString("</p>\n")
	return ast.WalkSkipChildren, nil
}

// renderLink writes a link the mail may carry; any other keeps its words and loses its destination.
func renderLink(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.Link)
	if !allowedLink(n.Destination) {
		return ast.WalkContinue, nil
	}
	if entering {
		writeOpenLink(w, n.Destination)
	} else {
		_, _ = w.WriteString("</a>")
	}
	return ast.WalkContinue, nil
}

// renderAutoLink writes a bare address or URL (<https://…>, or one Linkify found) as a link where it
// may be one, else as its text.
func renderAutoLink(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.AutoLink)
	url := n.URL(source)
	if n.AutoLinkType == ast.AutoLinkEmail && !bytes.HasPrefix(bytes.ToLower(url), []byte("mailto:")) {
		url = append([]byte("mailto:"), url...)
	}
	label := util.EscapeHTML(n.Label(source))
	if !allowedLink(url) {
		_, _ = w.Write(label)
		return ast.WalkContinue, nil
	}
	writeOpenLink(w, url)
	_, _ = w.Write(label)
	_, _ = w.WriteString("</a>")
	return ast.WalkContinue, nil
}

// renderImage writes a picture as a link to it, its description as the link's words (the address
// where it has none); a picture the mail may not link to leaves only its description.
func renderImage(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.Image)
	link := allowedLink(n.Destination)
	if entering {
		if link {
			writeOpenLink(w, n.Destination)
		}
		if !n.HasChildren() && link {
			_, _ = w.Write(util.EscapeHTML(n.Destination))
		}
		return ast.WalkContinue, nil
	}
	if link {
		_, _ = w.WriteString("</a>")
	}
	return ast.WalkContinue, nil
}

func renderBlockquote(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString(`<blockquote style="` + quoteStyle + "\">\n")
	} else {
		_, _ = w.WriteString("</blockquote>\n")
	}
	return ast.WalkContinue, nil
}

func writeOpenLink(w util.BufWriter, dest []byte) {
	_, _ = w.WriteString(`<a href="`)
	_, _ = w.Write(util.EscapeHTML(util.URLEscape(dest, true)))
	_, _ = w.WriteString(`">`)
}
