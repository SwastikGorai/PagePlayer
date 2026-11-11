package extract

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"testing"
)

const firstLine = "The town library reopened on Monday"

var local = []string{"127.0.0.1"}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func htmlPage(body string) *Page {
	return &Page{URL: "https://blog.example.com/post?x=1", Status: 200, ContentType: "text/html; charset=utf-8", Body: []byte(body)}
}

func TestFixturesExtractCleanText(t *testing.T) {
	junk := []string{"About us", "Contact", "Copyright", "cookie", "Popular posts", "Ten soups", "Advertisement",
		"newsletter", "Subscribe", "reader42", "Waste of money", "Post comment", "3 comments", "Wednesday", "Opening hours", "Breaking"}
	for _, name := range []string{"blog.html", "news.html", "comments.html", "table.html"} {
		t.Run(name, func(t *testing.T) {
			art, err := Readability{}.Extract(htmlPage(fixture(t, name)), Options{ExcludeSelectors: []string{".ad-slot"}}, 150)
			if err != nil {
				t.Fatal(err)
			}
			text := art.Text()
			if !strings.Contains(text, firstLine) || !strings.Contains(text, "ran out of chairs before lunch.") {
				t.Fatalf("article body missing:\n%s", text)
			}
			if !strings.Contains(art.Title, "ibrary reopens") || !strings.HasPrefix(text, art.Title) {
				t.Fatalf("title %q does not lead the text", art.Title)
			}
			for _, j := range junk {
				if strings.Contains(text, j) {
					t.Errorf("text contains page chrome %q", j)
				}
			}
		})
	}
}

func TestMetadata(t *testing.T) {
	blog, err := Readability{}.Extract(htmlPage(fixture(t, "blog.html")), Options{}, 150)
	if err != nil {
		t.Fatal(err)
	}
	if blog.Canonical != "https://blog.example.com/library-reopens" {
		t.Fatalf("canonical = %q", blog.Canonical)
	}
	news, err := Readability{}.Extract(htmlPage(fixture(t, "news.html")), Options{}, 150)
	if err != nil {
		t.Fatal(err)
	}
	if news.Canonical != "" || news.Published.UTC().Format("2006-01-02T15:04") != "2025-03-10T08:30" {
		t.Fatalf("canonical %q, published %v", news.Canonical, news.Published)
	}
	if news.Title != "Library reopens after two year renovation" {
		t.Fatalf("title = %q", news.Title)
	}
}

func TestSelectors(t *testing.T) {
	art, err := Readability{}.Extract(htmlPage(fixture(t, "comments.html")),
		Options{ContentSelector: "#post-7, #comments", ExcludeSelectors: []string{".comment-author", "#comments h2"}}, 150)
	if err != nil {
		t.Fatal(err)
	}
	text := art.Text()
	if !strings.Contains(text, firstLine) || !strings.Contains(text, "Waste of money") {
		t.Fatalf("content selector not honored:\n%s", text)
	}
	if strings.Contains(text, "grumpy_tom") || strings.Contains(text, "3 comments") || strings.Contains(text, "Post comment") {
		t.Fatalf("exclude selector not honored:\n%s", text)
	}
	if _, err := (Readability{}).Extract(htmlPage(fixture(t, "blog.html")), Options{ContentSelector: "p["}, 150); err == nil {
		t.Fatal("an invalid selector must be an error")
	}
}

func TestRotatingContentExtractsIdentically(t *testing.T) {
	tpl := fixture(t, "rotating.html")
	render := func(ago, related string) string {
		page := strings.NewReplacer("{{AGO}}", ago, "{{RELATED}}", related).Replace(tpl)
		art, err := Readability{}.Extract(htmlPage(page), Options{}, 150)
		if err != nil {
			t.Fatal(err)
		}
		return art.Text()
	}
	a := render("3 hours", `<li><a href="/a">Ten soups for winter</a></li><li><a href="/b">A walk along the canal</a></li>`)
	b := render("4 hours", `<li><a href="/c">How to mend a radio</a></li><li><a href="/d">The bridge at dusk</a></li>`)
	strip := func(s string) string {
		var keep []string
		for _, p := range strings.Split(s, "\n\n") {
			if !strings.HasPrefix(p, "Updated ") {
				keep = append(keep, p)
			}
		}
		return strings.Join(keep, "\n\n")
	}
	if strip(a) != strip(b) {
		t.Fatalf("rotating blocks leaked into the text:\n%s\n---\n%s", a, b)
	}
	if strings.Contains(a, "Ten soups") {
		t.Fatal("related posts were extracted")
	}
}

func TestArticleGate(t *testing.T) {
	cases := map[string]*Page{
		"status 404":       {URL: "https://x.test/", Status: 404, ContentType: "text/html", Body: []byte(fixture(t, "blog.html"))},
		"not HTML":         {URL: "https://x.test/", Status: 200, ContentType: "application/pdf", Body: []byte("%PDF")},
		"only 6 words":     htmlPage("<html><head><title>Hi</title></head><body><article><p>Nothing much to read here.</p></article></body></html>"),
		"minimum 150":      htmlPage("<html><body></body></html>"),
		"only 0 words":     htmlPage(""),
		"returned status ": {URL: "https://x.test/", Status: 500, ContentType: "text/html"},
	}
	for want, page := range cases {
		_, err := Readability{}.Extract(page, Options{}, 150)
		var na *NotArticleError
		if !errors.As(err, &na) || !strings.Contains(na.Reason, want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
}

func TestNormalizeURL(t *testing.T) {
	cases := map[string]string{
		"HTTPS://Blog.Example.com:443/Post?utm_source=x&b=2&a=1&fbclid=zz#top": "https://blog.example.com/Post?a=1&b=2",
		"http://example.com":                "http://example.com/",
		"http://example.com:8080/a?gclid=1": "http://example.com:8080/a",
		"https://user:pw@example.com/a/":    "https://example.com/a/",
	}
	for in, want := range cases {
		if got, err := NormalizeURL(in); err != nil || got != want {
			t.Errorf("NormalizeURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "/relative", "ftp://example.com/x", "javascript:alert(1)", "http://"} {
		if _, err := NormalizeURL(bad); err == nil {
			t.Errorf("NormalizeURL(%q) accepted", bad)
		}
	}
}

func TestBlockedRanges(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1",
		"0.0.0.0", "::1", "fe80::1", "fc00::1", "fd12::1", "::ffff:10.0.0.1", "::ffff:127.0.0.1", "224.0.0.1", "240.0.0.1"} {
		if !Blocked(netip.MustParseAddr(ip)) {
			t.Errorf("%s is not blocked", ip)
		}
	}
	for _, ip := range []string{"93.184.216.34", "2606:2800:220:1:248:1893:25c8:1946", "8.8.8.8"} {
		if Blocked(netip.MustParseAddr(ip)) {
			t.Errorf("%s is blocked", ip)
		}
	}
}

func TestFetchGuards(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big":
			w.Write(make([]byte, 4096))
		case "/hop":
			http.Redirect(w, r, "/page", http.StatusFound)
		case "/escape":
			http.Redirect(w, r, "http://other.example.net/", http.StatusFound)
		case "/page":
			if r.Header.Get("If-None-Match") == `"v1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"v1"`)
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<p>hello</p>"))
		}
	}))
	defer srv.Close()

	if _, err := (&Fetcher{}).Fetch(ctx, srv.URL+"/page", local, "", ""); !errors.Is(err, ErrBlocked) {
		t.Fatalf("loopback fetch without ALLOW_PRIVATE_FETCH: %v", err)
	}
	if _, err := (&Fetcher{}).Fetch(ctx, "http://localhost:1/", []string{"localhost"}, "", ""); !errors.Is(err, ErrBlocked) {
		t.Fatalf("a name resolving to loopback: %v", err)
	}
	if _, err := (&Fetcher{}).Fetch(ctx, "http://169.254.169.254/latest/meta-data", []string{"169.254.169.254"}, "", ""); !errors.Is(err, ErrBlocked) {
		t.Fatalf("metadata address: %v", err)
	}

	f := &Fetcher{AllowPrivate: true, MaxBytes: 1024}
	if _, err := f.Fetch(ctx, srv.URL+"/page", []string{"example.com"}, "", ""); !errors.Is(err, ErrBlocked) {
		t.Fatalf("unregistered domain: %v", err)
	}
	if _, err := f.Fetch(ctx, "file:///etc/passwd", nil, "", ""); !errors.Is(err, ErrBlocked) {
		t.Fatalf("file scheme: %v", err)
	}
	if _, err := f.Fetch(ctx, srv.URL+"/escape", local, "", ""); !errors.Is(err, ErrBlocked) {
		t.Fatalf("redirect to an unregistered domain: %v", err)
	}
	if _, err := f.Fetch(ctx, srv.URL+"/big", local, "", ""); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized body: %v", err)
	}
	page, err := f.Fetch(ctx, srv.URL+"/hop", local, "", "")
	if err != nil || page.Status != 200 || page.ETag != `"v1"` || !strings.HasSuffix(page.URL, "/page") {
		t.Fatalf("page = %+v, %v", page, err)
	}
	again, err := f.Fetch(ctx, srv.URL+"/page", local, page.ETag, "")
	if err != nil || !again.NotModified {
		t.Fatalf("conditional GET = %+v, %v", again, err)
	}
}

func TestRedirectToPrivateAddressIsBlocked(t *testing.T) {
	private := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("the private target was reached")
	}))
	defer private.Close()
	target, _ := url.Parse(private.URL)

	f := &Fetcher{}
	public := netip.MustParseAddr("93.184.216.34")
	if Blocked(public) {
		t.Fatal("test address is blocked")
	}
	err := f.control("tcp4", target.Host, nil)
	if !errors.Is(err, ErrBlocked) {
		t.Fatalf("dial to %s after a redirect: %v", target.Host, err)
	}
	if err := f.control("tcp4", "93.184.216.34:443", nil); err != nil {
		t.Fatalf("public address refused: %v", err)
	}
}
