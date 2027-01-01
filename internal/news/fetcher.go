package news

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	htmlTagRe    = regexp.MustCompile(`<[^>]+>`)
	whitespaceRe = regexp.MustCompile(`\s+`)
)

// Fetcher retrieves date-verified daily news bundles from Guardian API (if configured)
// or zero-key Google News RSS feeds.
type Fetcher struct {
	guardianAPIKey string
	guardianBase   string
	rssBase        string
	tz             *time.Location
	httpClient     *http.Client
}

// NewFetcher constructs a Fetcher. If guardianAPIKey is non-empty, Guardian API is used;
// otherwise zero-key Google News RSS is used.
func NewFetcher(guardianAPIKey, tzName string, timeout time.Duration) *Fetcher {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		loc = time.UTC
	}
	return &Fetcher{
		guardianAPIKey: strings.TrimSpace(guardianAPIKey),
		guardianBase:   "https://content.guardianapis.com",
		rssBase:        "https://news.google.com/rss/search",
		tz:             loc,
		httpClient:     &http.Client{Timeout: timeout},
	}
}

// FetchDay returns normalized articles published strictly on date (YYYY-MM-DD).
func (f *Fetcher) FetchDay(ctx context.Context, date string, perTopic int) (DayBundle, error) {
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return DayBundle{}, fmt.Errorf("news: invalid date %q: %w", date, err)
	}
	if perTopic <= 0 {
		perTopic = 8
	}
	if f.guardianAPIKey != "" {
		return f.fetchGuardian(ctx, date, perTopic)
	}
	return f.fetchGoogleRSS(ctx, date, perTopic)
}

type guardianResponse struct {
	Response struct {
		Results []struct {
			ID                 string `json:"id"`
			SectionID          string `json:"sectionId"`
			WebPublicationDate string `json:"webPublicationDate"`
			WebTitle           string `json:"webTitle"`
			WebURL             string `json:"webUrl"`
			Fields             struct {
				BodyText string `json:"bodyText"`
			} `json:"fields"`
		} `json:"results"`
	} `json:"response"`
}

func (f *Fetcher) fetchGuardian(ctx context.Context, date string, perTopic int) (DayBundle, error) {
	queries := []struct {
		topic   string
		section string
	}{
		{"sports", "sport"},
		{"entertainment", "film|music|culture|tv-and-radio"},
		{"current_affairs", "world|politics|business|technology"},
	}

	seen := map[string]bool{}
	var articles []Article
	for _, q := range queries {
		u := fmt.Sprintf(
			"%s/search?api-key=%s&from-date=%s&to-date=%s&section=%s&show-fields=bodyText&page-size=%d",
			strings.TrimRight(f.guardianBase, "/"),
			url.QueryEscape(f.guardianAPIKey),
			date,
			date,
			url.QueryEscape(q.section),
			perTopic,
		)
		body, err := f.httpGet(ctx, u)
		if err != nil {
			return DayBundle{}, fmt.Errorf("guardian %s: %w", q.topic, err)
		}
		var gr guardianResponse
		if err := json.Unmarshal(body, &gr); err != nil {
			return DayBundle{}, fmt.Errorf("guardian decode %s: %w", q.topic, err)
		}
		for _, r := range gr.Response.Results {
			if r.WebURL == "" || seen[r.WebURL] {
				continue
			}
			pubDate := r.WebPublicationDate
			if len(pubDate) >= 10 {
				pubDate = pubDate[:10]
			}
			if pubDate != date {
				continue
			}
			seen[r.WebURL] = true
			text := strings.TrimSpace(r.Fields.BodyText)
			articles = append(articles, Article{
				ID:            fmt.Sprintf("g-%d", len(articles)+1),
				Title:         strings.TrimSpace(r.WebTitle),
				URL:           r.WebURL,
				PublishedDate: pubDate,
				Topic:         q.topic,
				Body:          truncateText(text, 2500),
				FullText:      text != "",
				SourceName:    "The Guardian",
			})
		}
	}

	return DayBundle{
		Date:     date,
		Provider: "guardian",
		Articles: articles,
	}, nil
}

type rssFeed struct {
	Channel struct {
		Items []struct {
			Title       string `xml:"title"`
			Link        string `xml:"link"`
			PubDate     string `xml:"pubDate"`
			Description string `xml:"description"`
			Source      string `xml:"source"`
		} `xml:"item"`
	} `xml:"channel"`
}

func (f *Fetcher) fetchGoogleRSS(ctx context.Context, date string, perTopic int) (DayBundle, error) {
	parsedDate, _ := time.Parse("2006-01-02", date)
	nextDate := parsedDate.AddDate(0, 0, 1).Format("2006-01-02")

	queries := []struct {
		topic string
		query string
	}{
		{"sports", fmt.Sprintf("(cricket OR football OR tennis OR sports) after:%s before:%s", date, nextDate)},
		{"entertainment", fmt.Sprintf("(film OR movie OR music OR album OR celebrity) after:%s before:%s", date, nextDate)},
		{"current_affairs", fmt.Sprintf("(politics OR economy OR business OR technology) after:%s before:%s", date, nextDate)},
	}

	seen := map[string]bool{}
	var articles []Article
	for _, q := range queries {
		u := fmt.Sprintf("%s?q=%s&hl=en-IN&gl=IN&ceid=IN:en",
			strings.TrimRight(f.rssBase, "?"),
			url.QueryEscape(q.query),
		)
		body, err := f.httpGet(ctx, u)
		if err != nil {
			return DayBundle{}, fmt.Errorf("rss %s: %w", q.topic, err)
		}
		var feed rssFeed
		if err := xml.Unmarshal(body, &feed); err != nil {
			return DayBundle{}, fmt.Errorf("rss decode %s: %w", q.topic, err)
		}
		added := 0
		for _, item := range feed.Channel.Items {
			if added >= perTopic {
				break
			}
			link := strings.TrimSpace(item.Link)
			if link == "" || seen[link] {
				continue
			}
			pubDate := parsePubDateInTZ(item.PubDate, f.tz)
			if pubDate != date {
				continue
			}
			seen[link] = true
			desc := cleanHTML(item.Description)
			articles = append(articles, Article{
				ID:            fmt.Sprintf("r-%d", len(articles)+1),
				Title:         strings.TrimSpace(item.Title),
				URL:           link,
				PublishedDate: pubDate,
				Topic:         q.topic,
				Body:          truncateText(desc, 1500),
				FullText:      false,
				SourceName:    strings.TrimSpace(item.Source),
			})
			added++
		}
	}

	return DayBundle{
		Date:     date,
		Provider: "google_news_rss",
		Articles: articles,
	}, nil
}

func (f *Fetcher) httpGet(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "paheli-crossword-bot/1.0")
	resp, err := f.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return body, nil
}

func parsePubDateInTZ(raw string, loc *time.Location) string {
	raw = strings.TrimSpace(raw)
	layouts := []string{
		time.RFC1123Z,
		time.RFC1123,
		time.RFC822Z,
		time.RFC822,
		time.RFC3339,
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.In(loc).Format("2006-01-02")
		}
	}
	return ""
}

func cleanHTML(s string) string {
	unescaped := html.UnescapeString(s)
	noTags := htmlTagRe.ReplaceAllString(unescaped, " ")
	return strings.TrimSpace(whitespaceRe.ReplaceAllString(noTags, " "))
}

func truncateText(s string, maxChars int) string {
	if len(s) <= maxChars {
		return s
	}
	return strings.TrimSpace(s[:maxChars])
}
