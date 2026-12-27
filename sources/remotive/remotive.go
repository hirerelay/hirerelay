// SPDX-License-Identifier: Apache-2.0

// Package remotive reads the remote jobs of Remotive, an aggregator. The API needs no key. Its terms ask for at most
// four reads a day, for a link to the job on Remotive and for the name Remotive next to the job. The jobs come 24 hours
// late.
package remotive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hirerelay/hirerelay/sources"
	"github.com/hirerelay/hirerelay/sources/internal/htmltext"
	"github.com/hirerelay/hirerelay/sources/internal/httpjson"
)

const (
	Name    = "remotive"
	BaseURL = "https://remotive.com/api/remote-jobs"
)

const (
	minInterval       = 6 * time.Hour
	publicationLayout = "2006-01-02T15:04:05"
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

// Postings returns all jobs that Remotive gives. Remotive gives all of them in one response, so Postings does not use
// the queries. If Postings cannot read one job, it returns an error and no postings.
func (s *Source) Postings(ctx context.Context, _ []string) ([]sources.Posting, error) {
	var response struct {
		Jobs *[]json.RawMessage `json:"jobs"`
	}

	if err := httpjson.Get(ctx, s.client, s.baseURL, s.userAgent, &response); err != nil {
		return nil, fmt.Errorf("%s: %w", Name, err)
	}

	if response.Jobs == nil {
		return nil, fmt.Errorf("%s: %w", Name, errNoJobsList)
	}

	postings := make([]sources.Posting, 0, len(*response.Jobs))

	for _, payload := range *response.Jobs {
		posting, err := postingFrom(payload)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", Name, err)
		}

		postings = append(postings, posting)
	}

	return postings, nil
}

type jobPayload struct {
	ID              int64  `json:"id"`
	URL             string `json:"url"`
	Title           string `json:"title"`
	Company         string `json:"company_name"`
	Location        string `json:"candidate_required_location"`
	PublicationDate string `json:"publication_date"`
	Description     string `json:"description"`
}

func postingFrom(payload json.RawMessage) (sources.Posting, error) {
	var job jobPayload
	if err := json.Unmarshal(payload, &job); err != nil {
		return sources.Posting{}, fmt.Errorf("read a job: %w", err)
	}

	if job.ID == 0 {
		return sources.Posting{}, errors.New("a job has no ID")
	}

	postedAt, _ := time.Parse(publicationLayout, job.PublicationDate)

	return sources.Posting{
		ExternalID:  strconv.FormatInt(job.ID, 10),
		URL:         job.URL,
		Title:       html.UnescapeString(strings.TrimSpace(job.Title)),
		Company:     html.UnescapeString(strings.TrimSpace(job.Company)),
		Location:    strings.TrimSpace(job.Location),
		Workplace:   sources.WorkplaceRemote,
		Description: htmltext.PlainText(job.Description),
		PostedAt:    postedAt,
		Payload:     payload,
	}, nil
}
