package feed

import (
	"bytes"
	"crypto/sha1"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/web"
)

const MaxItems = 300

var languagePattern = regexp.MustCompile(`^[a-z]{2,3}(-[a-z0-9]{2,8})?$`)

var Categories = func() map[string][]string {
	raw, err := fs.ReadFile(web.Dir("shared"), "podcast-categories.json")
	if err != nil {
		panic(err)
	}
	var out map[string][]string
	if err := json.Unmarshal(raw, &out); err != nil {
		panic(err)
	}
	return out
}()

func SplitCategory(v string) (parent, sub string, ok bool) {
	parent, sub, _ = strings.Cut(v, " > ")
	subs, known := Categories[parent]
	return parent, sub, known && (sub == "" || slices.Contains(subs, sub))
}

func ValidLanguage(v string) bool { return languagePattern.MatchString(v) }

type rss struct {
	XMLName xml.Name `xml:"rss"`
	Version string   `xml:"version,attr"`
	ITunes  string   `xml:"xmlns:itunes,attr"`
	Atom    string   `xml:"xmlns:atom,attr"`
	Content string   `xml:"xmlns:content,attr"`
	Podcast string   `xml:"xmlns:podcast,attr"`
	Channel channel  `xml:"channel"`
}

type channel struct {
	Title         string    `xml:"title"`
	Link          string    `xml:"link"`
	Self          atomLink  `xml:"atom:link"`
	Language      string    `xml:"language"`
	Description   string    `xml:"description"`
	Copyright     string    `xml:"copyright,omitempty"`
	LastBuildDate string    `xml:"lastBuildDate,omitempty"`
	Generator     string    `xml:"generator"`
	RSSImage      *rssImage `xml:"image"`
	Type          string    `xml:"itunes:type"`
	Author        string    `xml:"itunes:author,omitempty"`
	Image         *image    `xml:"itunes:image"`
	Category      *category `xml:"itunes:category"`
	Explicit      bool      `xml:"itunes:explicit"`
	Owner         *owner    `xml:"itunes:owner"`
	NewFeedURL    string    `xml:"itunes:new-feed-url,omitempty"`
	Block         string    `xml:"itunes:block,omitempty"`
	GUID          string    `xml:"podcast:guid"`
	Locked        *locked   `xml:"podcast:locked"`
	Medium        string    `xml:"podcast:medium"`
	Items         []item    `xml:"item"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

type rssImage struct {
	URL   string `xml:"url"`
	Title string `xml:"title"`
	Link  string `xml:"link"`
}

type image struct {
	Href string `xml:"href,attr"`
}

type category struct {
	Text string    `xml:"text,attr"`
	Sub  *category `xml:"itunes:category"`
}

type owner struct {
	Name  string `xml:"itunes:name"`
	Email string `xml:"itunes:email"`
}

type locked struct {
	Owner string `xml:"owner,attr"`
	Value string `xml:",chardata"`
}

type guid struct {
	IsPermaLink bool   `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

type enclosure struct {
	URL    string `xml:"url,attr"`
	Length int64  `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}

type cdata struct {
	Value string `xml:",cdata"`
}

type item struct {
	Title       string    `xml:"title"`
	ITunesTitle string    `xml:"itunes:title"`
	Link        string    `xml:"link"`
	GUID        guid      `xml:"guid"`
	PubDate     string    `xml:"pubDate"`
	Description string    `xml:"description"`
	Content     cdata     `xml:"content:encoded"`
	Enclosure   enclosure `xml:"enclosure"`
	Duration    int       `xml:"itunes:duration"`
	EpisodeType string    `xml:"itunes:episodeType"`
	Image       *image    `xml:"itunes:image"`
	Explicit    bool      `xml:"itunes:explicit"`
}

func PodcastGUID(feedURL string) string {
	ns := []byte{0xea, 0xd4, 0xc2, 0x36, 0xbf, 0x58, 0x58, 0xc6, 0xa2, 0xc6, 0xa6, 0xb2, 0x8d, 0x12, 0x8c, 0xb6}
	name := strings.TrimRight(strings.TrimPrefix(strings.TrimPrefix(feedURL, "https://"), "http://"), "/")
	h := sha1.Sum(append(ns, name...))
	h[6] = h[6]&0x0f | 0x50
	h[8] = h[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

func Build(site store.Site, items []store.FeedItem, selfURL, audioBaseURL string) ([]byte, time.Time, error) {
	name := site.FeedTitle
	if name == "" {
		name = site.Name
	}
	description := site.FeedDescription
	if description == "" {
		description = "Audio versions of articles from " + site.Name + ", narrated by AI."
	}
	language := site.FeedLanguage
	if language == "" {
		language = "en"
	}
	link := "https://" + site.Domains[0] + "/"
	ch := channel{
		Title: name, Link: link, Language: language, Description: description, Copyright: site.FeedCopyright,
		Generator: "PagePlayer", Type: "episodic", Medium: "podcast", GUID: PodcastGUID(selfURL),
		Self:   atomLink{Href: selfURL, Rel: "self", Type: "application/rss+xml"},
		Author: site.FeedAuthor, Explicit: site.FeedExplicit, NewFeedURL: site.FeedNewURL,
	}
	if site.FeedBlock {
		ch.Block = "Yes"
	}
	var art *image
	if site.FeedImageURL != "" {
		art = &image{site.FeedImageURL}
		ch.Image = art
		ch.RSSImage = &rssImage{URL: site.FeedImageURL, Title: name, Link: link}
	}
	if parent, sub, ok := SplitCategory(site.FeedCategory); ok {
		ch.Category = &category{Text: parent}
		if sub != "" {
			ch.Category.Sub = &category{Text: sub}
		}
	}
	if site.FeedOwnerEmail != "" {
		ownerName := site.FeedOwnerName
		if ownerName == "" {
			ownerName = name
		}
		ch.Owner = &owner{Name: ownerName, Email: site.FeedOwnerEmail}
		ch.Locked = &locked{Owner: site.FeedOwnerEmail, Value: "yes"}
	}
	var updated time.Time
	for _, it := range items {
		if it.AudioBytes <= 0 {
			continue
		}
		published := it.ReadyAt
		if it.PublishedAt != nil {
			published = *it.PublishedAt
		}
		if it.ReadyAt.After(updated) {
			updated = it.ReadyAt
		}
		ch.Items = append(ch.Items, item{
			Title: it.Title, ITunesTitle: it.Title, Link: it.URL, GUID: guid{Value: it.PostID},
			PubDate:     published.UTC().Format(time.RFC1123Z),
			Description: fmt.Sprintf("AI-narrated audio version of \"%s\". Read the article: %s", it.Title, it.URL),
			Content: cdata{fmt.Sprintf(`<p>AI-narrated audio version of "%s".</p><p><a href="%s">Read the article</a></p>`,
				html.EscapeString(it.Title), html.EscapeString(it.URL))},
			Enclosure:   enclosure{URL: strings.TrimRight(audioBaseURL, "/") + "/" + it.AudioKey, Length: it.AudioBytes, Type: "audio/mpeg"},
			Duration:    (it.DurationMS + 500) / 1000,
			EpisodeType: "full",
			Image:       art,
			Explicit:    site.FeedExplicit,
		})
	}
	if !updated.IsZero() {
		ch.LastBuildDate = updated.UTC().Format(time.RFC1123Z)
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	err := enc.Encode(rss{
		Version: "2.0", ITunes: "http://www.itunes.com/dtds/podcast-1.0.dtd", Atom: "http://www.w3.org/2005/Atom",
		Content: "http://purl.org/rss/1.0/modules/content/", Podcast: "https://podcastindex.org/namespace/1.0", Channel: ch,
	})
	return buf.Bytes(), updated, err
}
