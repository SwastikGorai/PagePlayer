package feed

import (
	"encoding/xml"
	"strings"
	"testing"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/store"
)

func TestPodcastGUID(t *testing.T) {
	if got := PodcastGUID("https://mp3s.nashownotes.com/pc20rss.xml"); got != "917393e3-1b1e-5cef-ace4-edaa54e1f810" {
		t.Fatal(got)
	}
}

func TestSplitCategory(t *testing.T) {
	for v, want := range map[string]bool{
		"Technology": true, "News > Tech News": true, "Arts > Tech News": false, "Tech": false, "": false,
	} {
		if _, _, ok := SplitCategory(v); ok != want {
			t.Errorf("%q = %v", v, ok)
		}
	}
}

func TestBuild(t *testing.T) {
	site := store.Site{
		Name: "Blog", Domains: []string{"blog.test"}, FeedCategory: "News > Tech News", FeedLanguage: "en-gb",
		FeedImageURL: "https://blog.test/a.png", FeedOwnerEmail: "a@blog.test", FeedBlock: true,
	}
	items := []store.FeedItem{
		{PostID: "p1", Title: "A & B", URL: "https://blog.test/a", ReadyAt: time.Unix(0, 0), AudioKey: "a.mp3", AudioBytes: 10},
		{PostID: "p2", Title: "No audio", URL: "https://blog.test/b", ReadyAt: time.Unix(0, 0), AudioKey: "b.mp3"},
	}
	body, _, err := Build(site, items, "https://x.test/feed/blog.xml", "https://x.test/audio")
	if err != nil || xml.Unmarshal(body, new(struct{})) != nil {
		t.Fatal(err, string(body))
	}
	out := string(body)
	for _, want := range []string{
		`<itunes:category text="News">`, `<itunes:category text="Tech News">`, `<language>en-gb</language>`,
		`<itunes:block>Yes</itunes:block>`, `<podcast:locked owner="a@blog.test">yes</podcast:locked>`,
		`<podcast:guid>`, `<url>https://blog.test/a.png</url>`, `<itunes:episodeType>full</itunes:episodeType>`,
		`<content:encoded><![CDATA[<p>AI-narrated audio version of "A &amp; B".</p>`, `<lastBuildDate>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s\n%s", want, out)
		}
	}
	if strings.Contains(out, "No audio") {
		t.Error("an item without audio bytes is listed")
	}
}
