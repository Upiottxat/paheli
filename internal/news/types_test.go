package news

import "testing"

func TestForPersonaStripsNonFavouriteBodies(t *testing.T) {
	b := DayBundle{
		Date: "2026-12-30",
		Articles: []Article{
			{Title: "Cricket final win", Topic: "sports", Body: "Full sports story"},
			{Title: "New album drop", Topic: "entertainment", Body: "Full music story"},
			{Title: "City budget passed", Topic: "current_affairs", Body: "Full politics story"},
			{Title: "Local festival", Topic: "other", Body: "Full other story"},
		},
	}

	sp := b.ForPersona("sports_fan")
	if len(sp) != 4 {
		t.Fatalf("expected 4 views, got %d", len(sp))
	}
	if sp[0].Body != "Full sports story" {
		t.Fatalf("sports_fan should see sports body, got %q", sp[0].Body)
	}
	for i := 1; i < len(sp); i++ {
		if sp[i].Body != "" {
			t.Fatalf("sports_fan must NOT see body for article %d (%q), got %q", i, sp[i].Title, sp[i].Body)
		}
	}

	en := b.ForPersona("entertainment_fan")
	if en[1].Body == "" || en[0].Body != "" || en[2].Body != "" {
		t.Fatalf("unexpected entertainment_fan view: %+v", en)
	}

	ca := b.ForPersona("current_affairs_fan")
	if ca[2].Body == "" || ca[0].Body != "" || ca[1].Body != "" {
		t.Fatalf("unexpected current_affairs_fan view: %+v", ca)
	}
}

func TestByTopicCounts(t *testing.T) {
	b := DayBundle{
		Articles: []Article{
			{Topic: "sports"},
			{Topic: "sports"},
			{Topic: "entertainment"},
			{Topic: "current_affairs"},
		},
	}
	counts := b.ByTopicCounts()
	if counts["sports"] != 2 || counts["entertainment"] != 1 || counts["current_affairs"] != 1 {
		t.Fatalf("unexpected counts: %+v", counts)
	}
}
