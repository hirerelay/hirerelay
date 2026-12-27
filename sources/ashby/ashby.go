// SPDX-License-Identifier: Apache-2.0

// Package ashby reads the public career pages on Ashby, an applicant tracking system. The Job Postings API needs no
// key.
package ashby

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/hirerelay/hirerelay/sources"
	"github.com/hirerelay/hirerelay/sources/internal/htmltext"
	"github.com/hirerelay/hirerelay/sources/internal/httpjson"
)

const (
	Name    = "ashby"
	BaseURL = "https://api.ashbyhq.com/posting-api/job-board"
)

const jobsHost = "jobs.ashbyhq.com"

var (
	errInvalidSlug = errors.New("the slug can contain only letters, digits, ., - and _")
	errNoJobsList  = errors.New("the response has no jobs list")
)

var (
	slugPattern      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	postingIDPattern = regexp.MustCompile(`^[0-9A-Fa-f][0-9A-Fa-f-]{7,}$`)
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
	return sources.Info{Name: Name, Kind: sources.KindCareerPage}
}

// CareerPage checks that the career page exists. The API has no smaller request than the list of all jobs, and it does
// not give the name of the company, so the career page has no company. CareerPage returns sources.ErrNotFound if Ashby
// has no career page with the slug, and a *sources.StatusError for another status that is not 200.
func (s *Source) CareerPage(ctx context.Context, slug string) (sources.CareerPage, error) {
	if _, err := s.jobs(ctx, slug); err != nil {
		return sources.CareerPage{}, err
	}

	return sources.CareerPage{Slug: slug}, nil
}

// Postings returns the jobs that the career page lists. A job that is not listed has only a direct link, so Postings
// skips it. Postings returns the same errors as CareerPage. If Postings cannot read one job, it returns an error and no
// postings, so that the caller does not take a partial list for the complete one.
func (s *Source) Postings(ctx context.Context, slug string) ([]sources.Posting, error) {
	payloads, err := s.jobs(ctx, slug)
	if err != nil {
		return nil, err
	}

	postings := make([]sources.Posting, 0, len(payloads))

	for _, payload := range payloads {
		var job jobPayload
		if err := json.Unmarshal(payload, &job); err != nil {
			return nil, careerPageError(slug, fmt.Errorf("read a job: %w", err))
		}

		if job.unlisted() {
			continue
		}

		posting, err := job.posting(payload)
		if err != nil {
			return nil, careerPageError(slug, err)
		}

		postings = append(postings, posting)
	}

	return postings, nil
}

// Posting finds one job of the career page in the list of all jobs, because the API has no request for one job. Posting
// also finds a job that the career page does not list, because the user has its direct link. It returns
// sources.ErrNotFound if the career page does not have the job, and the same errors as CareerPage for the career page.
func (s *Source) Posting(ctx context.Context, slug, id string) (sources.Posting, error) {
	payloads, err := s.jobs(ctx, slug)
	if err != nil {
		return sources.Posting{}, err
	}

	for _, payload := range payloads {
		var job jobPayload
		if err := json.Unmarshal(payload, &job); err != nil {
			return sources.Posting{}, careerPageError(slug, fmt.Errorf("read a job: %w", err))
		}

		if strings.EqualFold(job.ID, id) {
			posting, err := job.posting(payload)
			if err != nil {
				return sources.Posting{}, careerPageError(slug, err)
			}

			return posting, nil
		}
	}

	return sources.Posting{}, careerPageError(slug, fmt.Errorf("job %q: %w", id, sources.ErrNotFound))
}

// PostingIDFromURL finds the career page slug and the job ID in the URL of a job on an Ashby career page or of its
// application form.
func (s *Source) PostingIDFromURL(u *url.URL) (slug, id string, ok bool) {
	if !strings.EqualFold(u.Hostname(), jobsHost) {
		return "", "", false
	}

	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segments) < 2 {
		return "", "", false
	}

	slug, id = segments[0], segments[1]

	return slug, id, slugPattern.MatchString(slug) && postingIDPattern.MatchString(id)
}

// SlugFromURL finds the career page slug in the URL of an Ashby career page or of a job on it.
func (s *Source) SlugFromURL(u *url.URL) (string, bool) {
	if !strings.EqualFold(u.Hostname(), jobsHost) {
		return "", false
	}

	slug, _, _ := strings.Cut(strings.Trim(u.Path, "/"), "/")

	return slug, slugPattern.MatchString(slug)
}

func (s *Source) jobs(ctx context.Context, slug string) ([]json.RawMessage, error) {
	if !slugPattern.MatchString(slug) {
		return nil, careerPageError(slug, errInvalidSlug)
	}

	var careerPage struct {
		Jobs *[]json.RawMessage `json:"jobs"`
	}

	if err := httpjson.Get(ctx, s.client, s.baseURL+"/"+slug, s.userAgent, &careerPage); err != nil {
		return nil, careerPageError(slug, err)
	}

	if careerPage.Jobs == nil {
		return nil, careerPageError(slug, errNoJobsList)
	}

	return *careerPage.Jobs, nil
}

func careerPageError(slug string, err error) error {
	return fmt.Errorf("ashby career page %q: %w", slug, err)
}

type jobPayload struct {
	ID                 string `json:"id"`
	Title              string `json:"title"`
	JobURL             string `json:"jobUrl"`
	Location           string `json:"location"`
	SecondaryLocations []struct {
		Location string `json:"location"`
	} `json:"secondaryLocations"`
	WorkplaceType   string `json:"workplaceType"`
	DescriptionHTML string `json:"descriptionHtml"`
	PublishedAt     string `json:"publishedAt"`
	IsListed        *bool  `json:"isListed"`
}

func (j jobPayload) unlisted() bool {
	return j.IsListed != nil && !*j.IsListed
}

func (j jobPayload) posting(payload json.RawMessage) (sources.Posting, error) {
	if j.ID == "" {
		return sources.Posting{}, errors.New("a job has no ID")
	}

	locations := []string{j.Location}
	for _, secondary := range j.SecondaryLocations {
		locations = append(locations, secondary.Location)
	}

	location := sources.JoinLocations(locations...)

	return sources.Posting{
		ExternalID:  j.ID,
		URL:         j.JobURL,
		Title:       strings.TrimSpace(j.Title),
		Location:    location,
		Workplace:   workplaceFrom(j.WorkplaceType, location),
		Description: htmltext.PlainText(j.DescriptionHTML),
		PostedAt:    publishedAt(j.PublishedAt),
		Payload:     payload,
	}, nil
}

func workplaceFrom(workplaceType, location string) sources.Workplace {
	switch workplaceType {
	case "Remote":
		return sources.WorkplaceRemote
	case "Hybrid":
		return sources.WorkplaceHybrid
	case "OnSite":
		return sources.WorkplaceOnsite
	default:
		return sources.WorkplaceFromLocation(location)
	}
}

// publishedAt gives the zero time for a missing date and for a date that is not RFC 3339, because one bad date must not
// drop the job or the career page.
func publishedAt(value string) time.Time {
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}
	}

	return at
}
