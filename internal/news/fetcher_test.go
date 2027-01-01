package news

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFetchGuardianFiltersDateAndDeduplicates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		section := r.URL.Query().Get("section")
		w.Header().Set("Content-Type", "application/json")
		if section == "sport" {
			_, _ = w.Write([]byte(`{"response":{"results":[
				{"id":"1","webPublicationDate":"2026-12-30T10:00:00Z","webTitle":"Cricket win","webUrl":"https://guardian/1","fields":{"bodyText":"Great match"}},
				{"id":"2","webPublicationDate":"2026-12-30T11:00:00Z","webTitle":"Dup win","webUrl":"https://guardian/1","fields":{"bodyText":"Dup"}},
				{"id":"3","webPublicationDate":"2026-12-29T23:59:00Z","webTitle":"Old story","webUrl":"https://guardian/old","fields":{"bodyText":"Old"}}
			]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"response":{"results":[]}}`))
	}))
	defer srv.Close()

	f := NewFetcher("secret-key", "UTC", 5*time.Second)
	f.guardianBase = srv.URL

	bundle, err := f.FetchDay(context.Background(), "2026-12-30", 5)
	if err != nil {
		t.Fatalf("FetchDay failed: %v", err)
	}
	if bundle.Provider != "guardian" || len(bundle.Articles) != 1 {
		t.Fatalf("expected 1 filtered guardian article, got %+v", bundle)
	}
	if !bundle.Articles[0].FullText || bundle.Articles[0].Body != "Great match" {
		t.Fatalf("unexpected article: %+v", bundle.Articles[0])
	}
}

func TestFetchGoogleRSSFiltersDateAndCleansHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel>
  <item>
    <title>Match headline</title>
    <link>https://news.example/1</link>
    <pubDate>Wed, 30 Dec 2026 08:30:00 GMT</pubDate>
    <description>&lt;a href="x"&gt;Match&lt;/a&gt;   summary text</description>
    <source>ESPN</source>
  </item>
  <item>
    <title>Wrong day</title>
    <link>https://news.example/2</link>
    <pubDate>Tue, 29 Dec 2026 08:30:00 GMT</pubDate>
    <description>Old</description>
    <source>BBC</source>
  </item>
</channel></rss>`))
	}))
	defer srv.Close()

	f := NewFetcher("", "UTC", 5*time.Second)
	f.rssBase = srv.URL

	bundle, err := f.FetchDay(context.Background(), "2026-12-30", 2)
	if err != nil {
		t.Fatalf("FetchDay failed: %v", err)
	}
	if bundle.Provider != "google_news_rss" || len(bundle.Articles) != 1 {
		t.Fatalf("expected 1 unique RSS article, got %+v", bundle)
	}
	if bundle.Articles[0].Body != "Match summary text" {
		t.Fatalf("expected cleaned HTML body, got %q", bundle.Articles[0].Body)
	}
}

func TestFetchDayErrorsAndHelpers(t *testing.T) {
	f := NewFetcher("", "Invalid/Timezone", 0)
	if _, err := f.FetchDay(context.Background(), "not-a-date", 5); err == nil {
		t.Fatal("expected error for invalid date")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	f.rssBase = srv.URL
	if _, err := f.FetchDay(context.Background(), "2026-12-30", 5); err == nil {
		t.Fatal("expected error for HTTP 500")
	}

	if got := truncateText(strings.Repeat("a", 20), 5); len(got) != 5 {
		t.Fatalf("expected truncated len 5, got %d", len(got))
	}
	if got := parsePubDateInTZ("not a date", time.UTC); got != "" {
		t.Fatalf("expected empty string for unparseable date, got %q", got)
	}
}
