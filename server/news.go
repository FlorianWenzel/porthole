package main

// Headlines for the face that looks like a newspaper, from any RSS feeds
// (several, with commas between them). Fetched every few minutes; a headline that was not there before can be shown the moment it comes in.

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const newsEvery = 3 * time.Minute

type News struct {
	Feed   string // the feeds' addresses, with commas between; "": no news
	Client *http.Client

	// OnNew is called with each headline that was not in the feeds before
	// (not with those of the first reading), the newest last.
	OnNew func(headline string)

	mu        sync.Mutex
	headlines []string
	known     map[string]bool // every headline seen so far; nil before the first reading
}

// Headline gives the headline for a moment: a new one each minute, round
// and round through those of the feed. "" if there are none.
func (n *News) Headline(now time.Time) string {
	if n == nil {
		return ""
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.headlines) == 0 {
		return ""
	}
	return n.headlines[(now.Hour()*60+now.Minute())%len(n.headlines)]
}

// Fetch reads the feeds and keeps their headlines, taking one from each in
// turn so that the paper is a mix.
func (n *News) Fetch(ctx context.Context) error {
	var each [][]string
	var last error
	for _, address := range strings.Split(n.Feed, ",") {
		titles, err := n.read(ctx, strings.TrimSpace(address))
		if err != nil {
			last = err
			continue
		}
		each = append(each, titles)
	}
	var headlines []string
	seen := map[string]bool{}
	for i := 0; len(headlines) < 40; i++ {
		more := false
		for _, titles := range each {
			if i < len(titles) {
				more = true
				if !seen[titles[i]] {
					seen[titles[i]] = true
					headlines = append(headlines, titles[i])
				}
			}
		}
		if !more {
			break
		}
	}
	if len(headlines) == 0 {
		if last == nil {
			last = fmt.Errorf("the feeds have no headlines")
		}
		return last
	}
	n.mu.Lock()
	n.headlines = headlines
	var fresh []string
	first := n.known == nil
	if first {
		n.known = map[string]bool{}
	}
	for _, headline := range headlines {
		if !n.known[headline] {
			n.known[headline] = true
			fresh = append(fresh, headline)
		}
	}
	if len(n.known) > 5000 { // start over rather than remember for ever
		n.known = map[string]bool{}
		for _, headline := range headlines {
			n.known[headline] = true
		}
	}
	n.mu.Unlock()
	if !first && n.OnNew != nil {
		// The feeds list the newest first; hand them on oldest first.
		for i := len(fresh) - 1; i >= 0; i-- {
			n.OnNew(fresh[i])
		}
	}
	return nil
}

// Not news: what feeds carry besides.
var notNews = []string{"podcast", "newsletter", "news-überblick", "newsblog", "liveblog", "live:", "quiz", "rätsel", "video:", "sz plus", "anzeige"}

var programmes = []string{"tagesschau", "tagesthemen", "nachtmagazin", "mittagsmagazin", "morgenmagazin", "heute journal", "wetter deutschland"}

func (n *News) read(ctx context.Context, address string) ([]string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "porthole (a desk display)")
	response, err := n.Client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the feed %s answered %d", address, response.StatusCode)
	}
	var feed struct {
		Items []struct {
			Title string `xml:"title"`
		} `xml:"channel>item"`
		Entries []struct {
			Title string `xml:"title"`
		} `xml:"entry"` // Atom
	}
	if err := xml.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&feed); err != nil {
		return nil, err
	}
	var titles []string
titles:
	for _, item := range append(feed.Items, feed.Entries...) {
		title := strings.Join(strings.Fields(item.Title), " ")
		if title == "" {
			continue
		}
		lower := strings.ToLower(title)
		for _, word := range notNews {
			if strings.Contains(lower, word) {
				continue titles
			}
		}
		// A broadcaster's feed also lists its programmes ("tagesschau
		// 20:00 Uhr"): those begin with the programme's name.
		for _, programme := range programmes {
			if strings.HasPrefix(lower, programme) {
				continue titles
			}
		}
		titles = append(titles, title)
	}
	return titles, nil
}

// Keep reads the feeds now and every few minutes. It does not return.
func (n *News) Keep(logf func(string, ...any)) {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		err := n.Fetch(ctx)
		cancel()
		if err != nil {
			logf("the news: %v", err)
		}
		time.Sleep(newsEvery)
	}
}

// The news the paper face prints, and the paper's name; set once at start.
var (
	news      *News
	paperName = "The Daily Porthole"
)
