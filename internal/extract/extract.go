package extract

import (
	"bytes"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	readability "codeberg.org/readeck/go-readability/v2"
	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
)

type Options struct {
	ContentSelector  string
	ExcludeSelectors []string
}

type Article struct {
	Title      string
	Published  time.Time
	Canonical  string
	Paragraphs []string
	Words      int
}

func (a *Article) Text() string {
	return strings.Join(a.Paragraphs, "\n\n")
}

type NotArticleError struct {
	Reason string
}

func (e *NotArticleError) Error() string { return "not an article: " + e.Reason }

type Extractor interface {
	Extract(page *Page, opts Options, minWords int) (*Article, error)
}

type Readability struct{}

var _ Extractor = Readability{}

var (
	canonicalLink = cascadia.MustCompile(`link[rel~="canonical"][href]`)
	titleTag      = cascadia.MustCompile("title")

	skipped = set("script", "style", "noscript", "template", "nav", "aside", "footer", "form", "button",
		"svg", "iframe", "figure", "table", "pre", "select", "textarea", "video", "audio", "canvas", "head")
	blocks = set("html", "body", "div", "p", "section", "article", "main", "header", "h1", "h2", "h3", "h4",
		"h5", "h6", "ul", "ol", "li", "blockquote", "dl", "dt", "dd", "hr", "details", "summary", "address")
)

func set(names ...string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

// Inspection is what the extractor found on a page, without the word-count gate.
type Inspection struct {
	Article *Article // the article as far as extraction got; nil only on a hard error
	Matches int      // elements matched by Options.ContentSelector (0 when it is empty)
	Problem string   // why the page would be rejected; "" when it would be accepted
}

func (Readability) Extract(page *Page, opts Options, minWords int) (*Article, error) {
	ins, err := Readability{}.Inspect(page, opts, minWords)
	if err != nil {
		return nil, err
	}
	if ins.Problem != "" {
		return nil, &NotArticleError{ins.Problem}
	}
	return ins.Article, nil
}

// Inspect runs the extractor the way the worker does. Hard failures (bad status,
// non-HTML content type, unparseable HTML, an invalid selector) come back as
// errors; too few words is not one: the partial article is returned with Problem set.
func (Readability) Inspect(page *Page, opts Options, minWords int) (*Inspection, error) {
	if page.Status != http.StatusOK {
		return nil, &NotArticleError{fmt.Sprintf("the page returned status %d", page.Status)}
	}
	if mt, _, _ := mime.ParseMediaType(page.ContentType); mt != "text/html" && mt != "application/xhtml+xml" {
		return nil, &NotArticleError{fmt.Sprintf("content type %q is not HTML", page.ContentType)}
	}
	pageURL, err := url.Parse(page.URL)
	if err != nil {
		return nil, err
	}
	doc, err := html.Parse(bytes.NewReader(page.Body))
	if err != nil {
		return nil, &NotArticleError{"the page is not parseable HTML"}
	}

	art := &Article{}
	if n := cascadia.Query(doc, canonicalLink); n != nil {
		if ref, err := pageURL.Parse(attr(n, "href")); err == nil {
			art.Canonical, _ = NormalizeURL(ref.String())
		}
	}
	if n := cascadia.Query(doc, titleTag); n != nil {
		art.Title = clean(inlineText(n))
	}
	if err := removeExcluded(doc, opts.ExcludeSelectors); err != nil {
		return nil, err
	}
	var selected []string
	var matches int
	if opts.ContentSelector != "" {
		s, err := cascadia.Compile(opts.ContentSelector)
		if err != nil {
			return nil, fmt.Errorf("extract: content selector %q: %w", opts.ContentSelector, err)
		}
		found := cascadia.QueryAll(doc, s)
		matches = len(found)
		for _, n := range found {
			blockText(n, &selected)
		}
	}

	readable, err := readability.FromDocument(doc, pageURL)
	if err == nil {
		if t := clean(readable.Title()); t != "" {
			art.Title = t
		}
		if t, err := readable.PublishedTime(); err == nil {
			art.Published = t
		}
	}
	switch {
	case opts.ContentSelector != "":
		art.Paragraphs = selected
	case err == nil && readable.Node != nil:
		blockText(readable.Node, &art.Paragraphs)
	}
	if art.Title != "" && (len(art.Paragraphs) == 0 || art.Paragraphs[0] != art.Title) {
		art.Paragraphs = append([]string{art.Title}, art.Paragraphs...)
	}
	for _, p := range art.Paragraphs {
		art.Words += len(strings.Fields(p))
	}
	ins := &Inspection{Article: art, Matches: matches}
	if art.Words < minWords {
		ins.Problem = fmt.Sprintf("only %d words of article text (minimum %d)", art.Words, minWords)
	}
	return ins, nil
}

func removeExcluded(doc *html.Node, selectors []string) error {
	for _, sel := range selectors {
		s, err := cascadia.Compile(sel)
		if err != nil {
			return fmt.Errorf("extract: exclude selector %q: %w", sel, err)
		}
		for _, n := range cascadia.QueryAll(doc, s) {
			if n.Parent != nil {
				n.Parent.RemoveChild(n)
			}
		}
	}
	return nil
}

func blockText(n *html.Node, out *[]string) {
	var buf strings.Builder
	flush := func() {
		if s := clean(buf.String()); s != "" {
			*out = append(*out, s)
		}
		buf.Reset()
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch {
		case c.Type == html.TextNode:
			buf.WriteString(c.Data)
		case c.Type != html.ElementNode || skipped[c.Data]:
		case c.Data == "br":
			buf.WriteString(" ")
		case blocks[c.Data]:
			flush()
			blockText(c, out)
		default:
			buf.WriteString(inlineText(c))
		}
	}
	flush()
}

func inlineText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case c.Type == html.TextNode:
				b.WriteString(c.Data)
			case c.Type == html.ElementNode && !skipped[c.Data]:
				if blocks[c.Data] || c.Data == "br" {
					b.WriteString(" ")
				}
				walk(c)
			}
		}
	}
	walk(n)
	return b.String()
}

func clean(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

var badgeScript = cascadia.MustCompile("script[data-site-key]")

func HasBadge(body []byte, siteKey string) bool {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return false
	}
	for _, node := range cascadia.QueryAll(doc, badgeScript) {
		for _, attr := range node.Attr {
			if attr.Key == "data-site-key" && attr.Val == siteKey {
				return true
			}
		}
	}
	return false
}

func CheckSelector(selector string) error {
	if selector == "" {
		return nil
	}
	if _, err := cascadia.Compile(selector); err != nil {
		return fmt.Errorf("invalid CSS selector %q: %v", selector, err)
	}
	return nil
}
