// SPDX-License-Identifier: Apache-2.0

// Package greenhouse reads the public job boards of Greenhouse, an applicant tracking system. The Job Board API needs
// no key.
package greenhouse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hirerelay/hirerelay/sources"
	"github.com/hirerelay/hirerelay/sources/internal/htmltext"
	"github.com/hirerelay/hirerelay/sources/internal/httpjson"
)

const (
	Name    = "greenhouse"
	BaseURL = "https://boards-api.greenhouse.io/v1/boards"
)

var (
	errInvalidSlug      = errors.New("the slug can contain only letters, digits, - and _")
	errInvalidPostingID = errors.New("the posting ID can contain only digits")
	errNoJobsList       = errors.New("the response has no jobs list")
)

var (
	slugPattern      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	postingIDPattern = regexp.MustCompile(`^[0-9]+$`)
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
	return sources.Info{Name: Name, Kind: sources.KindBoard}
}

// Board returns sources.ErrNotFound if Greenhouse has no board with the slug, and a *sources.StatusError for another
// status that is not 200.
func (s *Source) Board(ctx context.Context, slug string) (sources.Board, error) {
	var board struct {
		Name string `json:"name"`
	}

	if err := s.get(ctx, slug, "", &board); err != nil {
		return sources.Board{}, err
	}

	return sources.Board{Slug: slug, Company: board.Name}, nil
}

// Postings returns all open postings of the board. It returns the same errors as Board. If Postings cannot read one
// posting, it returns an error and no postings, so that the caller does not take a
// partial list for the complete one.
func (s *Source) Postings(ctx context.Context, slug string) ([]sources.Posting, error) {
	var board struct {
		Jobs *[]json.RawMessage `json:"jobs"`
	}

	if err := s.get(ctx, slug, "/jobs?content=true", &board); err != nil {
		return nil, err
	}

	if board.Jobs == nil {
		return nil, boardError(slug, errNoJobsList)
	}

	postings := make([]sources.Posting, 0, len(*board.Jobs))

	for _, payload := range *board.Jobs {
		posting, err := postingFrom(payload)
		if err != nil {
			return nil, boardError(slug, err)
		}

		postings = append(postings, posting)
	}

	return postings, nil
}

// Posting returns one open posting of the board. It returns sources.ErrNotFound if the board does not have the posting,
// and the same errors as Board for the board.
func (s *Source) Posting(ctx context.Context, slug, id string) (sources.Posting, error) {
	if !postingIDPattern.MatchString(id) {
		return sources.Posting{}, boardError(slug, errInvalidPostingID)
	}

	var payload json.RawMessage

	err := s.get(ctx, slug, "/jobs/"+id, &payload)
	if errors.Is(err, sources.ErrNotFound) {
		return sources.Posting{}, boardError(slug, fmt.Errorf("job %s: %w", id, sources.ErrNotFound))
	}

	if err != nil {
		return sources.Posting{}, err
	}

	posting, err := postingFrom(payload)
	if err != nil {
		return sources.Posting{}, boardError(slug, err)
	}

	return posting, nil
}

// PostingIDFromURL finds the board slug and the posting ID in the URL of a job on a Greenhouse board, of its embedded
// application form, or of the Job Board API.
func (s *Source) PostingIDFromURL(u *url.URL) (slug, id string, ok bool) {
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")

	switch strings.ToLower(u.Hostname()) {
	case "boards.greenhouse.io", "job-boards.greenhouse.io":
		switch {
		case segments[0] == "embed":
			slug, id = u.Query().Get("for"), u.Query().Get("token")
		case len(segments) == 3 && segments[1] == "jobs":
			slug, id = segments[0], segments[2]
		}
	case "boards-api.greenhouse.io":
		if len(segments) == 5 && segments[0] == "v1" && segments[1] == "boards" && segments[3] == "jobs" {
			slug, id = segments[2], segments[4]
		}
	}

	return slug, id, slugPattern.MatchString(slug) && postingIDPattern.MatchString(id)
}

// SlugFromURL finds the board slug in the URL of a Greenhouse board, of a job on it, or of the Job Board API.
func (s *Source) SlugFromURL(u *url.URL) (string, bool) {
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")

	var slug string

	switch strings.ToLower(u.Hostname()) {
	case "boards.greenhouse.io", "job-boards.greenhouse.io":
		slug = segments[0]
		if slug == "embed" {
			slug = u.Query().Get("for")
		}
	case "boards-api.greenhouse.io":
		if len(segments) >= 3 && segments[0] == "v1" && segments[1] == "boards" {
			slug = segments[2]
		}
	}

	return slug, slugPattern.MatchString(slug)
}

func (s *Source) get(ctx context.Context, slug, path string, target any) error {
	if !slugPattern.MatchString(slug) {
		return boardError(slug, errInvalidSlug)
	}

	if err := httpjson.Get(ctx, s.client, s.baseURL+"/"+slug+path, s.userAgent, target); err != nil {
		return boardError(slug, err)
	}

	return nil
}

// publishedAt gives the zero time for a missing date and for a date that is not RFC 3339, because one bad date must not
// drop the job or the board.
func publishedAt(value string) time.Time {
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}
	}

	return at
}

func boardError(slug string, err error) error {
	return fmt.Errorf("greenhouse board %q: %w", slug, err)
}

type jobPayload struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	AbsoluteURL string `json:"absolute_url"`
	CompanyName string `json:"company_name"`
	Location    struct {
		Name string `json:"name"`
	} `json:"location"`
	Content        string `json:"content"`
	FirstPublished string `json:"first_published"`
}

func postingFrom(payload json.RawMessage) (sources.Posting, error) {
	var job jobPayload
	if err := json.Unmarshal(payload, &job); err != nil {
		return sources.Posting{}, fmt.Errorf("read a job: %w", err)
	}

	if job.ID == 0 {
		return sources.Posting{}, errors.New("a job has no ID")
	}

	return sources.Posting{
		ExternalID:  strconv.FormatInt(job.ID, 10),
		URL:         job.AbsoluteURL,
		Title:       strings.TrimSpace(job.Title),
		Company:     strings.TrimSpace(job.CompanyName),
		Location:    strings.TrimSpace(job.Location.Name),
		Workplace:   sources.WorkplaceFromLocation(job.Location.Name),
		Description: htmltext.PlainText(html.UnescapeString(job.Content)),
		PostedAt:    publishedAt(job.FirstPublished),
		Payload:     payload,
	}, nil
}
