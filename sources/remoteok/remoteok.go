// SPDX-License-Identifier: Apache-2.0

// Package remoteok reads the remote jobs of Remote OK, an aggregator. The API needs no key. Its terms ask for a link to
// the job on Remote OK and for the name Remote OK next to the job, and they do not allow the Remote OK logo.
package remoteok

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"

	"github.com/hirerelay/hirerelay/sources"
	"github.com/hirerelay/hirerelay/sources/internal/htmltext"
	"github.com/hirerelay/hirerelay/sources/internal/httpjson"
)

const (
	Name    = "remoteok"
	BaseURL = "https://remoteok.com/api"
)

const minInterval = time.Hour

var errNoJobsList = errors.New("the response is not a list of jobs")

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

// Postings returns the latest jobs, about 100. The API has no search, so Postings does not use the queries. The first
// item of the response is the legal notice of Remote OK, not a job, so Postings skips the items without an ID. If
// Postings cannot read one job, it returns an error and no postings.
func (s *Source) Postings(ctx context.Context, _ []string) ([]sources.Posting, error) {
	var payloads *[]json.RawMessage

	if err := httpjson.Get(ctx, s.client, s.baseURL, s.userAgent, &payloads); err != nil {
		return nil, fmt.Errorf("%s: %w", Name, err)
	}

	if payloads == nil {
		return nil, fmt.Errorf("%s: %w", Name, errNoJobsList)
	}

	postings := make([]sources.Posting, 0, len(*payloads))

	for _, payload := range *payloads {
		posting, isJob, err := postingFrom(payload)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", Name, err)
		}

		if isJob {
			postings = append(postings, posting)
		}
	}

	return postings, nil
}

type jobPayload struct {
	ID          json.RawMessage `json:"id"`
	URL         string          `json:"url"`
	Position    string          `json:"position"`
	Company     string          `json:"company"`
	Location    string          `json:"location"`
	Date        string          `json:"date"`
	Description string          `json:"description"`
}

func postingFrom(payload json.RawMessage) (sources.Posting, bool, error) {
	var job jobPayload
	if err := json.Unmarshal(payload, &job); err != nil {
		return sources.Posting{}, false, fmt.Errorf("read a job: %w", err)
	}

	id := strings.Trim(string(job.ID), `"`)
	if id == "" || id == "null" {
		return sources.Posting{}, false, nil
	}

	postedAt, _ := time.Parse(time.RFC3339, job.Date)

	posting := sources.Posting{
		ExternalID:  id,
		URL:         job.URL,
		Title:       html.UnescapeString(strings.TrimSpace(job.Position)),
		Company:     html.UnescapeString(strings.TrimSpace(job.Company)),
		Location:    strings.TrimSpace(job.Location),
		Workplace:   sources.WorkplaceRemote,
		Description: htmltext.PlainText(job.Description),
		PostedAt:    postedAt,
		Payload:     payload,
	}

	return posting, true, nil
}
