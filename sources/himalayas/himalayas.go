// SPDX-License-Identifier: Apache-2.0

// Package himalayas reads the remote jobs of Himalayas, an aggregator. The API needs no key. Its terms ask for a
// visible link to the job on Himalayas, and they do not allow to pass the jobs on to other job sites. Himalayas caches
// its responses for an hour.
package himalayas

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
	Name    = "himalayas"
	BaseURL = "https://himalayas.app/jobs/api"
)

const (
	minInterval = time.Hour
	pageSize    = 20
	searchPages = 3
	worldwide   = "Worldwide"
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
	return &Source{client: client, baseURL: strings.TrimSuffix(baseURL, "/"), userAgent: userAgent}
}

func (s *Source) Info() sources.Info {
	return sources.Info{Name: Name, Kind: sources.KindAggregator, MinInterval: minInterval}
}

// Postings searches the jobs for each query, newest first, and returns the jobs of the first three pages of each
// search without repeats. Without queries, it returns the newest page of all jobs. If Postings cannot read one job, it
// returns an error and no postings.
func (s *Source) Postings(ctx context.Context, queries []string) ([]sources.Posting, error) {
	addresses := s.searchAddresses(queries)
	postings := make([]sources.Posting, 0)
	seen := make(map[string]bool)

	for _, pages := range addresses {
		for _, address := range pages {
			page, err := s.page(ctx, address)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", Name, err)
			}

			for _, posting := range page {
				if !seen[posting.ExternalID] {
					seen[posting.ExternalID] = true
					postings = append(postings, posting)
				}
			}

			if len(page) < pageSize {
				break
			}
		}
	}

	return postings, nil
}

// searchAddresses gives the addresses of the pages to read for each query, in their order. Without a query that is
// not blank, it gives the address of the newest page of all jobs.
func (s *Source) searchAddresses(queries []string) [][]string {
	var addresses [][]string

	for _, query := range queries {
		query = strings.TrimSpace(query)
		if query == "" {
			continue
		}

		pages := make([]string, searchPages)
		for i := range pages {
			parameters := url.Values{"q": {query}, "sort": {"recent"}, "page": {strconv.Itoa(i + 1)}}
			pages[i] = s.baseURL + "/search?" + parameters.Encode()
		}

		addresses = append(addresses, pages)
	}

	if len(addresses) == 0 {
		return [][]string{{s.baseURL + "?limit=" + strconv.Itoa(pageSize)}}
	}

	return addresses
}

func (s *Source) page(ctx context.Context, address string) ([]sources.Posting, error) {
	var page struct {
		Jobs *[]json.RawMessage `json:"jobs"`
	}

	if err := httpjson.Get(ctx, s.client, address, s.userAgent, &page); err != nil {
		return nil, err
	}

	if page.Jobs == nil {
		return nil, errNoJobsList
	}

	postings := make([]sources.Posting, 0, len(*page.Jobs))

	for _, payload := range *page.Jobs {
		posting, err := postingFrom(payload)
		if err != nil {
			return nil, err
		}

		postings = append(postings, posting)
	}

	return postings, nil
}

type jobPayload struct {
	GUID                 string   `json:"guid"`
	Title                string   `json:"title"`
	Company              string   `json:"companyName"`
	LocationRestrictions []string `json:"locationRestrictions"`
	Description          string   `json:"description"`
	PubDate              int64    `json:"pubDate"`
}

func postingFrom(payload json.RawMessage) (sources.Posting, error) {
	var job jobPayload
	if err := json.Unmarshal(payload, &job); err != nil {
		return sources.Posting{}, fmt.Errorf("read a job: %w", err)
	}

	if job.GUID == "" {
		return sources.Posting{}, errors.New("a job has no guid")
	}

	location := sources.JoinLocations(job.LocationRestrictions...)
	if location == "" {
		location = worldwide
	}

	var postedAt time.Time
	if job.PubDate > 0 {
		postedAt = time.Unix(job.PubDate, 0).UTC()
	}

	return sources.Posting{
		ExternalID:  job.GUID,
		URL:         job.GUID,
		Title:       html.UnescapeString(strings.TrimSpace(job.Title)),
		Company:     html.UnescapeString(strings.TrimSpace(job.Company)),
		Location:    location,
		Workplace:   sources.WorkplaceRemote,
		Description: htmltext.PlainText(job.Description),
		PostedAt:    postedAt,
		Payload:     payload,
	}, nil
}
