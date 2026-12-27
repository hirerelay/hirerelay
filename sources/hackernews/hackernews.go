// SPDX-License-Identifier: Apache-2.0

// Package hackernews reads the jobs of the monthly "Ask HN: Who is hiring?" thread of Hacker News through the HN Search
// API of Algolia, which needs no key. Each top-level comment of the thread is one job in free text. The rules of the
// thread ask to start it with a line that names the company, the role and the location, separated by "|".
package hackernews

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hirerelay/hirerelay/sources"
	"github.com/hirerelay/hirerelay/sources/internal/htmltext"
	"github.com/hirerelay/hirerelay/sources/internal/httpjson"
)

const (
	Name    = "hackernews"
	BaseURL = "https://hn.algolia.com/api/v1"
	ItemURL = "https://news.ycombinator.com/item?id="
)

const (
	minInterval       = time.Hour
	threadAuthor      = "whoishiring"
	threadTitlePrefix = "Ask HN: Who is hiring?"
	storiesToCheck    = 10
	maxTitleLength    = 120
	fieldSeparator    = "|"
	shortenedMark     = "…"
)

var (
	errNoThread      = errors.New(`no "Who is hiring?" thread`)
	errNoStoriesList = errors.New("the response has no list of stories")
	errNoComments    = errors.New("the thread has no list of comments")
)

type Source struct {
	client    *http.Client
	baseURL   string
	userAgent string
}

// New makes a source that sends its requests through client to baseURL with the userAgent header. Give BaseURL, or
// the URL of a test server.
func New(client *http.Client, baseURL, userAgent string) *Source {
	return &Source{client: client, baseURL: strings.TrimSuffix(baseURL, "/"), userAgent: userAgent}
}

func (s *Source) Info() sources.Info {
	return sources.Info{Name: Name, Kind: sources.KindAggregator, MinInterval: minInterval}
}

// Postings returns the jobs of the newest "Who is hiring?" thread. The thread has no search, so Postings does not use
// the queries. The first line of a comment becomes the title. Its first part becomes the company, and all its parts
// after the company become the location, because the parts have no fixed order. Postings skips deleted comments. If
// Postings cannot read one comment, it returns an error and no postings.
func (s *Source) Postings(ctx context.Context, _ []string) ([]sources.Posting, error) {
	threadID, err := s.newestThread(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Name, err)
	}

	postings, err := s.threadPostings(ctx, threadID)
	if err != nil {
		return nil, fmt.Errorf("%s: thread %s: %w", Name, threadID, err)
	}

	return postings, nil
}

func (s *Source) newestThread(ctx context.Context) (string, error) {
	parameters := url.Values{
		"tags":        {"story,author_" + threadAuthor},
		"hitsPerPage": {strconv.Itoa(storiesToCheck)},
	}

	var response struct {
		Hits *[]struct {
			ObjectID string `json:"objectID"`
			Title    string `json:"title"`
		} `json:"hits"`
	}

	address := s.baseURL + "/search_by_date?" + parameters.Encode()
	if err := httpjson.Get(ctx, s.client, address, s.userAgent, &response); err != nil {
		return "", err
	}

	if response.Hits == nil {
		return "", errNoStoriesList
	}

	for _, story := range *response.Hits {
		if strings.HasPrefix(story.Title, threadTitlePrefix) {
			return story.ObjectID, nil
		}
	}

	return "", errNoThread
}

func (s *Source) threadPostings(ctx context.Context, threadID string) ([]sources.Posting, error) {
	var thread struct {
		Children *[]json.RawMessage `json:"children"`
	}

	address := s.baseURL + "/items/" + url.PathEscape(threadID)
	if err := httpjson.Get(ctx, s.client, address, s.userAgent, &thread); err != nil {
		return nil, err
	}

	if thread.Children == nil {
		return nil, errNoComments
	}

	postings := make([]sources.Posting, 0, len(*thread.Children))

	for _, payload := range *thread.Children {
		posting, isJob, err := postingFrom(payload)
		if err != nil {
			return nil, err
		}

		if isJob {
			postings = append(postings, posting)
		}
	}

	return postings, nil
}

type commentPayload struct {
	ID        int64  `json:"id"`
	Text      string `json:"text"`
	CreatedAt string `json:"created_at"`
}

func postingFrom(payload json.RawMessage) (sources.Posting, bool, error) {
	var comment commentPayload
	if err := json.Unmarshal(payload, &comment); err != nil {
		return sources.Posting{}, false, fmt.Errorf("read a comment: %w", err)
	}

	text := htmltext.PlainText(comment.Text)
	if comment.ID == 0 || text == "" {
		return sources.Posting{}, false, nil
	}

	withoutReplies, err := withoutChildren(payload)
	if err != nil {
		return sources.Posting{}, false, err
	}

	header, _, _ := strings.Cut(text, "\n")
	company, rest, hasFields := strings.Cut(header, fieldSeparator)

	posting := sources.Posting{
		ExternalID:  strconv.FormatInt(comment.ID, 10),
		URL:         ItemURL + strconv.FormatInt(comment.ID, 10),
		Title:       shortened(header, maxTitleLength),
		Workplace:   sources.WorkplaceFromLocation(header),
		Description: text,
		Payload:     withoutReplies,
	}

	if hasFields {
		posting.Company = strings.TrimSpace(company)
		posting.Location = strings.TrimSpace(rest)
	}

	posting.PostedAt, _ = time.Parse(time.RFC3339, comment.CreatedAt)

	return posting, true, nil
}

func withoutChildren(payload json.RawMessage) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil {
		return nil, fmt.Errorf("read a comment: %w", err)
	}

	delete(fields, "children")

	return json.Marshal(fields)
}

// shortened cuts the text after the last whole word that fits in limit characters and marks the cut.
func shortened(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}

	cut := string([]rune(text)[:limit])
	if space := strings.LastIndexByte(cut, ' '); space > 0 {
		cut = cut[:space]
	}

	return strings.TrimRight(cut, " ,.;:|-") + shortenedMark
}
