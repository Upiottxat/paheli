package news

// PersonaTopics maps each player persona to the news topics where it reads full articles.
var PersonaTopics = map[string]map[string]bool{
	"sports_fan":          {"sports": true},
	"entertainment_fan":   {"entertainment": true},
	"current_affairs_fan": {"current_affairs": true},
}

// Article is a normalized, date-verified news article used by the creator and player.
type Article struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	URL           string `json:"url"`
	PublishedDate string `json:"published_date"` // YYYY-MM-DD, strictly matching DayBundle.Date
	Topic         string `json:"topic"`          // sports | entertainment | current_affairs | other
	Body          string `json:"body"`
	FullText      bool   `json:"full_text"`
	SourceName    string `json:"source_name"`
}

// DayBundle holds all fetched articles for a single calendar date.
type DayBundle struct {
	Date     string    `json:"date"`
	Provider string    `json:"provider"`
	Articles []Article `json:"articles"`
}

// PersonaView is the information-restricted article representation exposed to a player persona.
// Body is intentionally omitted (empty) for topics outside the persona's full-article list.
type PersonaView struct {
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
}

// ForPersona returns articles filtered for persona: full Body on allowed topics, Title only otherwise.
func (b DayBundle) ForPersona(persona string) []PersonaView {
	allowed := PersonaTopics[persona]
	out := make([]PersonaView, 0, len(b.Articles))
	for _, a := range b.Articles {
		v := PersonaView{Title: a.Title}
		if allowed[a.Topic] {
			v.Body = a.Body
		}
		out = append(out, v)
	}
	return out
}

// ByTopicCounts returns the number of articles per topic in the bundle.
func (b DayBundle) ByTopicCounts() map[string]int {
	counts := map[string]int{}
	for _, a := range b.Articles {
		counts[a.Topic]++
	}
	return counts
}
