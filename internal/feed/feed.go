package feed

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/store"
)

const MaxItems = 300

type rss struct {
	XMLName xml.Name `xml:"rss"`
	Version string   `xml:"version,attr"`
	ITunes  string   `xml:"xmlns:itunes,attr"`
	Atom    string   `xml:"xmlns:atom,attr"`
	Channel channel  `xml:"channel"`
}

type channel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Self        atomLink  `xml:"atom:link"`
	Language    string    `xml:"language"`
	Description string    `xml:"description"`
	Author      string    `xml:"itunes:author,omitempty"`
	Image       *image    `xml:"itunes:image"`
	Category    *category `xml:"itunes:category"`
	Explicit    bool      `xml:"itunes:explicit"`
	Owner       *owner    `xml:"itunes:owner"`
	Items       []item    `xml:"item"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

type image struct {
	Href string `xml:"href,attr"`
}

type category struct {
	Text string `xml:"text,attr"`
}

type owner struct {
	Name  string `xml:"itunes:name"`
	Email string `xml:"itunes:email"`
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

type item struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	GUID        guid      `xml:"guid"`
	PubDate     string    `xml:"pubDate"`
	Description string    `xml:"description"`
	Enclosure   enclosure `xml:"enclosure"`
	Duration    int       `xml:"itunes:duration"`
	Explicit    bool      `xml:"itunes:explicit"`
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
	ch := channel{
		Title: name, Link: "https://" + site.Domains[0] + "/", Language: "en", Description: description,
		Self:   atomLink{Href: selfURL, Rel: "self", Type: "application/rss+xml"},
		Author: site.FeedAuthor, Explicit: site.FeedExplicit,
	}
	if site.FeedImageURL != "" {
		ch.Image = &image{site.FeedImageURL}
	}
	if site.FeedCategory != "" {
		ch.Category = &category{site.FeedCategory}
	}
	if site.FeedOwnerEmail != "" {
		ch.Owner = &owner{Name: name, Email: site.FeedOwnerEmail}
	}
	var updated time.Time
	for _, it := range items {
		published := it.ReadyAt
		if it.PublishedAt != nil {
			published = *it.PublishedAt
		}
		if it.ReadyAt.After(updated) {
			updated = it.ReadyAt
		}
		ch.Items = append(ch.Items, item{
			Title: it.Title, Link: it.URL, GUID: guid{Value: it.PostID},
			PubDate:     published.UTC().Format(time.RFC1123Z),
			Description: fmt.Sprintf("AI-narrated audio version of \"%s\". Read the article: %s", it.Title, it.URL),
			Enclosure:   enclosure{URL: strings.TrimRight(audioBaseURL, "/") + "/" + it.AudioKey, Length: it.AudioBytes, Type: "audio/mpeg"},
			Duration:    (it.DurationMS + 500) / 1000,
			Explicit:    site.FeedExplicit,
		})
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	err := enc.Encode(rss{
		Version: "2.0", ITunes: "http://www.itunes.com/dtds/podcast-1.0.dtd", Atom: "http://www.w3.org/2005/Atom", Channel: ch,
	})
	return buf.Bytes(), updated, err
}
