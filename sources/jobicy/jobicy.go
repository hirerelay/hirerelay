// SPDX-License-Identifier: Apache-2.0

// Package jobicy reads the remote jobs of Jobicy, an aggregator. The API needs no key. Its terms ask to name Jobicy as
// the source of each job and to keep the links to the jobs on Jobicy. The feed has the jobs of the last 7 days, and
// they come 3 hours late.
package jobicy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hirerelay/hirerelay/sources"
	"github.com/hirerelay/hirerelay/sources/internal/htmltext"
	"github.com/hirerelay/hirerelay/sources/internal/httpjson"
)

const (
	Name    = "jobicy"
	BaseURL = "https://jobicy.com/api/jobs"
)

const (
	minInterval  = time.Hour
	pageSize     = 100
	maxPages     = 3
	minTagLength = 2
	maxTagLength = 140
	tagSeparator = ","
)

var errNoJobsList = errors.New("the response has no jobs list")

type Source struct {
	client    *http.Client
	baseURL   string
	userAgent string
}

// New makes a source that sends its requests through client to baseURL with the userAgent header. Give BaseURL, or
// the URL of a test server.
func New(client *http.Client, baseURL, userAgent string) *Source {
	return &Source{client: client, baseURL: baseURL, userAgent: userAgent}
}

func (s *Source) Info() sources.Info {
	return sources.Info{Name: Name, Kind: sources.KindAggregator, MinInterval: minInterval}
}

// Postings returns the latest jobs that contain one of the queries, without repeats: at most three pages of 100 jobs
// for each request. Jobicy finds the jobs that contain any tag of one request, so Postings sends the queries together.
// It sends more than one request only if the queries together are longer than Jobicy allows. Without queries, Postings
// returns the latest jobs of all kinds. If Postings cannot read one job, it returns an error and no postings.
func (s *Source) Postings(ctx context.Context, queries []string) ([]sources.Posting, error) {
	postings := make([]sources.Posting, 0)
	seen := make(map[string]bool)

	for _, tags := range tagListsOf(queries) {
		found, err := s.search(ctx, tags)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", Name, err)
		}

		for _, posting := range found {
			if !seen[posting.ExternalID] {
				seen[posting.ExternalID] = true
				postings = append(postings, posting)
			}
		}
	}

	return postings, nil
}

func (s *Source) search(ctx context.Context, tags string) ([]sources.Posting, error) {
	var postings []sources.Posting

	cursor := ""

	for range maxPages {
		page, err := s.page(ctx, tags, cursor)
		if err != nil {
			return nil, err
		}

		if page.Jobs == nil {
			return nil, errNoJobsList
		}

		for _, payload := range *page.Jobs {
			posting, err := postingFrom(payload)
			if err != nil {
				return nil, err
			}

			postings = append(postings, posting)
		}

		if !page.HasMore || page.NextCursor == "" {
			break
		}

		cursor = page.NextCursor
	}

	return postings, nil
}

type pagePayload struct {
	Jobs       *[]json.RawMessage `json:"jobs"`
	NextCursor string             `json:"nextCursor"`
	HasMore    bool               `json:"hasMore"`
}

func (s *Source) page(ctx context.Context, tags, cursor string) (pagePayload, error) {
	parameters := url.Values{"count": {strconv.Itoa(pageSize)}}
	if tags != "" {
		parameters.Set("tag", tags)
	}

	if cursor != "" {
		parameters.Set("cursor", cursor)
	}

	var page pagePayload
	err := httpjson.Get(ctx, s.client, s.baseURL+"?"+parameters.Encode(), s.userAgent, &page)

	return page, err
}

// tagListsOf joins the queries into lists of tags that Jobicy accepts in one request. A comma in a query becomes a
// space, because a comma separates the tags. A query that is too short or too long for a tag is skipped. If no query
// is left, tagListsOf gives one empty list, which asks for all jobs.
func tagListsOf(queries []string) []string {
	var lists []string

	current := ""

	for _, query := range queries {
		tag := strings.Join(strings.Fields(strings.ReplaceAll(query, tagSeparator, " ")), " ")
		if len(tag) < minTagLength || len(tag) > maxTagLength {
			continue
		}

		switch {
		case current == "":
			current = tag
		case len(current)+len(tagSeparator)+len(tag) <= maxTagLength:
			current += tagSeparator + tag
		default:
			lists = append(lists, current)
			current = tag
		}
	}

	return append(lists, current)
}

type jobPayload struct {
	ID          int64  `json:"id"`
	URL         string `json:"url"`
	Title       string `json:"jobTitle"`
	Company     string `json:"companyName"`
	Geo         string `json:"jobGeo"`
	Description string `json:"jobDescription"`
	PubDate     string `json:"pubDate"`
}

func postingFrom(payload json.RawMessage) (sources.Posting, error) {
	var job jobPayload
	if err := json.Unmarshal(payload, &job); err != nil {
		return sources.Posting{}, fmt.Errorf("read a job: %w", err)
	}

	if job.ID == 0 {
		return sources.Posting{}, errors.New("a job has no ID")
	}

	postedAt, _ := time.Parse(time.RFC3339, job.PubDate)

	return sources.Posting{
		ExternalID:  strconv.FormatInt(job.ID, 10),
		URL:         job.URL,
		Title:       html.UnescapeString(strings.TrimSpace(job.Title)),
		Company:     html.UnescapeString(strings.TrimSpace(job.Company)),
		Location:    html.UnescapeString(strings.TrimSpace(job.Geo)),
		Workplace:   sources.WorkplaceRemote,
		Description: htmltext.PlainText(job.Description),
		PostedAt:    postedAt,
		Payload:     payload,
	}, nil
}
