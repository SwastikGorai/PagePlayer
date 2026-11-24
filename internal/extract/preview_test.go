package extract

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestInspect(t *testing.T) {
	short := htmlPage("<html><head><title>Hi</title></head><body><article><p>Nothing much to read here.</p></article></body></html>")
	_, err := (Readability{}).Extract(short, Options{}, 150)
	var na *NotArticleError
	if !errors.As(err, &na) || !strings.Contains(na.Reason, "only 6 words") {
		t.Fatalf("Extract of a short page = %v", err)
	}
	ins, err := (Readability{}).Inspect(short, Options{}, 150)
	if err != nil || ins.Problem == "" || !strings.Contains(ins.Problem, "only 6 words") ||
		ins.Article == nil || ins.Article.Words != 6 {
		t.Fatalf("Inspect of a short page = %+v, %v", ins, err)
	}
	if _, err := (Readability{}).Inspect(&Page{URL: "https://x.test/", Status: 404, ContentType: "text/html"}, Options{}, 150); err == nil {
		t.Fatal("a non-200 status must stay a hard error")
	}
	if _, err := (Readability{}).Inspect(&Page{URL: "https://x.test/", Status: 200, ContentType: "application/pdf"}, Options{}, 150); err == nil {
		t.Fatal("a non-HTML content type must stay a hard error")
	}
	if _, err := (Readability{}).Inspect(htmlPage("<p>x</p>"), Options{ContentSelector: "p["}, 150); err == nil {
		t.Fatal("an invalid selector must stay a hard error")
	}

	body := `<div><p>one two three</p><p class="ad">four five</p><p>six seven</p></div>`
	ins, err = (Readability{}).Inspect(htmlPage(body), Options{ContentSelector: "p", ExcludeSelectors: []string{".ad"}}, 3)
	if err != nil || ins.Problem != "" {
		t.Fatalf("Inspect = %+v, %v", ins, err)
	}
	if ins.Matches != 2 {
		t.Fatalf("Matches = %d, want 2", ins.Matches)
	}
	counts, err := CountMatches([]byte(body), []string{".ad"}, "p")
	if err != nil || !slices.Equal(counts, []int{ins.Matches}) {
		t.Fatalf("CountMatches = %v, %v", counts, err)
	}
	counts, err = CountMatches([]byte(body), []string{".ad"}, "p", "h1", "p[")
	if err != nil || !slices.Equal(counts, []int{ins.Matches, 0, -1}) {
		t.Fatalf("CountMatches of a list = %v, %v", counts, err)
	}
	if _, err := CountMatches([]byte(body), []string{"p["}, "p"); err == nil {
		t.Fatal("CountMatches must reject an invalid exclude selector")
	}
}

func TestSanitizeForPreview(t *testing.T) {
	const script = "window.__picker = 1;"
	const css = "p.pp-x { color: teal }"
	page := `<html><head><base href="https://evil.example/old/"><meta http-equiv="refresh" content="0">
<link rel="preload" as="font" href="/f.woff2"><link rel="stylesheet" href="/s.css"><title>Old base</title></head>
<body onload="go()"><form action="/search"><p onclick="x()">Hello <a href="javascript:evil()">bad</a> <a href="/good">good</a></p></form>
<iframe srcdoc="<b>x</b>"></iframe><script>alert(1)</script><img src=" javascript:evil()" onerror="y()">
</body></html>`
	out, err := SanitizeForPreview([]byte(page), "https://site.example/post?a=1", "", script, css)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(out)
	for _, want := range []string{
		`<head><base href="https://site.example/post?a=1"/>`,
		`<meta name="referrer" content="no-referrer"/>`,
		css,
		"<script>" + script,
		`rel="stylesheet"`,
		"Hello", `href="/good"`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("preview lacks %q:\n%s", want, doc)
		}
	}
	for _, gone := range []string{
		"evil.example/old", "http-equiv", "preload", "onload", "onclick", "onerror", "javascript:",
		"srcdoc", "<iframe", "<form", "alert(1)",
	} {
		if strings.Contains(doc, gone) {
			t.Errorf("preview keeps %q:\n%s", gone, doc)
		}
	}
	if n := strings.Count(doc, "<script"); n != 1 {
		t.Errorf("%d script tags, want only the picker", n)
	}
}

func TestSanitizeForPreviewFragment(t *testing.T) {
	out, err := SanitizeForPreview([]byte(`<p>Hi <script>bad()</script> <a href="JAVASCRIPT:x()">no</a></p>`), "https://site.example/", "", "var a = 1;", "")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(out)
	for _, want := range []string{"<html", "<body>", "Hi", "<script>var a = 1;</script>"} {
		if !strings.Contains(doc, want) {
			t.Errorf("fragment lacks %q:\n%s", want, doc)
		}
	}
	if strings.Contains(doc, "bad()") || strings.Contains(doc, "javascript:") || strings.Count(doc, "<script") != 1 {
		t.Errorf("fragment keeps junk:\n%s", doc)
	}
}

func TestSanitizeForPreviewDecodesLatin1(t *testing.T) {
	out, err := SanitizeForPreview([]byte("<html><head><meta charset=\"iso-8859-1\"></head><body><p>caf\xe9</p></body></html>"), "https://site.example/", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "caf\u00e9") {
		t.Fatalf("the latin-1 page was not decoded:\n%s", out)
	}
}

func TestSanitizeForPreviewHeaderCharset(t *testing.T) {
	// "你好" in GBK: only the Content-Type header carries the charset.
	page := "<html><head><title>x</title></head><body><p>\xc4\xe3\xba\xc3</p></body></html>"
	out, err := SanitizeForPreview([]byte(page), "https://site.example/", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "你好") {
		t.Fatalf("a page with no charset hint must not decode as gbk:\n%s", out)
	}
	out, err = SanitizeForPreview([]byte(page), "https://site.example/", "text/html; charset=gbk", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "你好") {
		t.Fatalf("the Content-Type charset was ignored:\n%s", out)
	}
}
