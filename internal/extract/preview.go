package extract

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

var (
	dropped  = set("script", "noscript", "iframe", "frame", "frameset", "object", "embed", "applet", "base", "template", "dialog")
	urlAttrs = set("href", "src", "action", "poster", "data", "xlink:href", "background", "cite", "formaction")
)

// CountMatches parses the page once, removes the excluded elements and counts
// the elements matching each selector, the way Inspect does. counts[i] is -1
// when selectors[i] does not compile; the error is only for unparseable HTML
// or an invalid exclude selector.
func CountMatches(body []byte, exclude []string, selectors ...string) ([]int, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("extract: the page is not parseable HTML")
	}
	if err := removeExcluded(doc, exclude); err != nil {
		return nil, err
	}
	counts := make([]int, len(selectors))
	for i, selector := range selectors {
		s, err := cascadia.Compile(selector)
		if err != nil {
			counts[i] = -1
			continue
		}
		counts[i] = len(cascadia.QueryAll(doc, s))
	}
	return counts, nil
}

// SanitizeForPreview turns a fetched page into a self-contained HTML document
// that is safe to serve into a sandboxed iframe: scripts, plugins and event
// handlers are gone, forms are unwrapped, and the picker script and stylesheet
// are inlined. pageURL is the final URL after redirects; it becomes the injected
// <base>, so the page's own relative URLs still resolve against the user's site.
func SanitizeForPreview(body []byte, pageURL, contentType, script, css string) ([]byte, error) {
	reader, err := charset.NewReader(bytes.NewReader(body), contentType)
	if err != nil {
		return nil, err
	}
	doc, err := html.Parse(reader)
	if err != nil {
		return nil, fmt.Errorf("extract: the page is not parseable HTML")
	}
	sanitize(doc)
	head, bodyEl := ensureElement(doc, "head"), ensureElement(doc, "body")
	first := head.FirstChild
	for _, n := range []*html.Node{
		element("base", html.Attribute{Key: "href", Val: pageURL}),
		element("meta", html.Attribute{Key: "name", Val: "referrer"}, html.Attribute{Key: "content", Val: "no-referrer"}),
		textElement("style", css),
	} {
		head.InsertBefore(n, first)
	}
	if script != "" {
		bodyEl.AppendChild(textElement("script", script))
	}
	var out bytes.Buffer
	if err := html.Render(&out, doc); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func sanitize(n *html.Node) {
	if n.Type == html.ElementNode {
		stripAttrs(n)
	}
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode {
			switch {
			case dropped[c.Data], c.Data == "link" && !stylesheetLink(c), c.Data == "meta" && attr(c, "http-equiv") != "":
				n.RemoveChild(c)
				c = next
				continue
			case c.Data == "form":
				unwrapForm(n, c)
				c = next
				continue
			}
		}
		sanitize(c)
		c = next
	}
}

func unwrapForm(parent, form *html.Node) {
	for c := form.FirstChild; c != nil; {
		next := c.NextSibling
		form.RemoveChild(c)
		parent.InsertBefore(c, form)
		sanitize(c)
		c = next
	}
	parent.RemoveChild(form)
}

func stripAttrs(n *html.Node) {
	keep := n.Attr[:0]
	for _, a := range n.Attr {
		switch {
		case strings.HasPrefix(strings.ToLower(a.Key), "on"), a.Key == "srcdoc":
		case urlAttrs[a.Key] && hostileURL(a.Val):
		default:
			keep = append(keep, a)
		}
	}
	n.Attr = keep
}

func stylesheetLink(n *html.Node) bool {
	for _, f := range strings.Fields(strings.ToLower(attr(n, "rel"))) {
		if f == "stylesheet" {
			return true
		}
	}
	return false
}

func hostileURL(v string) bool {
	clean := strings.Map(func(r rune) rune {
		if r <= ' ' || r == 0x7f || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, v)
	return strings.HasPrefix(strings.ToLower(clean), "javascript:") || strings.HasPrefix(strings.ToLower(clean), "vbscript:")
}

func element(name string, attrs ...html.Attribute) *html.Node {
	return &html.Node{Type: html.ElementNode, Data: name, Attr: attrs}
}

func textElement(name, text string) *html.Node {
	n := element(name)
	if text != "" {
		n.AppendChild(&html.Node{Type: html.TextNode, Data: text})
	}
	return n
}

func ensureElement(parent *html.Node, name string) *html.Node {
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == name {
			return c
		}
	}
	n := element(name)
	parent.AppendChild(n)
	return n
}
