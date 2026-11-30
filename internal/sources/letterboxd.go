package sources

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"
)

const letterboxdNS = "https://letterboxd.com"

type LetterboxdClient struct {
	username   string
	httpClient *http.Client
}

func NewLetterboxdClient(username string) *LetterboxdClient {
	return &LetterboxdClient{
		username: username,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				MaxIdleConnsPerHost: 5,
			},
		},
	}
}

type LetterboxdMovie struct {
	Title     string
	Year      int
	Rating    float64
	WatchedAt time.Time
	URL       string
	PosterURL string
}

type lbRSS struct {
	Channel lbChannel `xml:"channel"`
}

type lbChannel struct {
	Items []lbItem `xml:"item"`
}

type lbItem struct {
	Link        string  `xml:"link"`
	Description string  `xml:"description"`
	FilmTitle   string  `xml:"https://letterboxd.com filmTitle"`
	FilmYear    int     `xml:"https://letterboxd.com filmYear"`
	Rating      float64 `xml:"https://letterboxd.com memberRating"`
	WatchedDate string  `xml:"https://letterboxd.com watchedDate"`
}

var imgSrcRe = regexp.MustCompile(`<img[^>]+src="([^"]+)"`)

// RecentMovies returns up to 4 diary entries from the user's Letterboxd RSS feed.
func (c *LetterboxdClient) RecentMovies(ctx context.Context) ([]LetterboxdMovie, error) {
	feedURL, err := safeURL("https://letterboxd.com", c.username, "rss")
	if err != nil {
		return nil, fmt.Errorf("letterboxd feed URL: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL+"/", nil)
	if err != nil {
		return nil, fmt.Errorf("letterboxd request: %w", err)
	}
	req.Header.Set("Accept", "application/rss+xml, application/xml, text/xml")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("letterboxd fetch: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("letterboxd read: %w", err)
	}

	var feed lbRSS
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, fmt.Errorf("letterboxd parse: %w", err)
	}

	var movies []LetterboxdMovie
	for _, item := range feed.Channel.Items {
		if item.WatchedDate == "" {
			continue
		}
		if len(movies) >= 4 {
			break
		}
		watchedAt, _ := time.Parse("2006-01-02", item.WatchedDate)
		var posterURL string
		if m := imgSrcRe.FindStringSubmatch(item.Description); len(m) > 1 {
			posterURL = m[1]
		}
		movies = append(movies, LetterboxdMovie{
			Title:     item.FilmTitle,
			Year:      item.FilmYear,
			Rating:    item.Rating,
			WatchedAt: watchedAt,
			URL:       item.Link,
			PosterURL: posterURL,
		})
	}
	return movies, nil
}
