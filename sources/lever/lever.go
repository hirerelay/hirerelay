// SPDX-License-Identifier: Apache-2.0

// Package lever reads the public job sites of Lever, an applicant tracking system. The Postings API needs no key.
// Lever keeps the sites of its global instance and of its EU instance apart, so each instance is a separate source.
package lever

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/hirerelay/hirerelay/sources"
	"github.com/hirerelay/hirerelay/sources/internal/htmltext"
	"github.com/hirerelay/hirerelay/sources/internal/httpjson"
)

// Instance is one installation of Lever. Name is the name of the source, APIURL is the URL of the Postings API, and
// JobsHost is the host of the job sites that people open in a browser.
type Instance struct {
	Name     string
	APIURL   string
	JobsHost string
}

var (
	Global = Instance{Name: "lever", APIURL: "https://api.lever.co/v0/postings", JobsHost: "jobs.lever.co"}
	EU     = Instance{Name: "lever-eu", APIURL: "https://api.eu.lever.co/v0/postings", JobsHost: "jobs.eu.lever.co"}
)

var (
	errInvalidSlug      = errors.New("the slug can contain only letters, digits, ., - and _")
	errInvalidPostingID = errors.New("the posting ID can contain only hexadecimal digits and -")
	errNoPostingsList   = errors.New("the response has no postings list")
)

var (
	slugPattern      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	postingIDPattern = regexp.MustCompile(`^[0-9A-Fa-f][0-9A-Fa-f-]{7,}$`)
)

type Source struct {
	client    *http.Client
	instance  Instance
	userAgent string
}

// New makes a source that sends its requests through client to the API of instance with the userAgent header. Give
// Global or EU, or an instance with the URL of a test server.
func New(client *http.Client, instance Instance, userAgent string) *Source {
	instance.APIURL = strings.TrimSuffix(instance.APIURL, "/")
	return &Source{client: client, instance: instance, userAgent: userAgent}
}

func (s *Source) Info() sources.Info {
	return sources.Info{Name: s.instance.Name, Kind: sources.KindCareerPage}
}

// CareerPage asks for one posting to check that the site exists. Lever does not give the name of the company, so the
// career page has no company. CareerPage returns sources.ErrNotFound if the instance has no site with the slug, and a
// *sources.StatusError for another status that is not 200.
func (s *Source) CareerPage(ctx context.Context, slug string) (sources.CareerPage, error) {
	var postings []json.RawMessage
	if err := s.get(ctx, slug, "", "&limit=1", &postings); err != nil {
		return sources.CareerPage{}, err
	}

	return sources.CareerPage{Slug: slug}, nil
}

// Postings returns all published postings of the site. It returns the same errors as CareerPage. If Postings cannot
// read one posting, it returns an error and no postings, so that the caller does not take a partial list for the
// complete one.
func (s *Source) Postings(ctx context.Context, slug string) ([]sources.Posting, error) {
	var payloads *[]json.RawMessage
	if err := s.get(ctx, slug, "", "", &payloads); err != nil {
		return nil, err
	}

	if payloads == nil {
		return nil, s.careerPageError(slug, errNoPostingsList)
	}

	postings := make([]sources.Posting, 0, len(*payloads))

	for _, payload := range *payloads {
		posting, err := postingFrom(payload)
		if err != nil {
			return nil, s.careerPageError(slug, err)
		}

		postings = append(postings, posting)
	}

	return postings, nil
}

// Posting returns one published posting of the site. It returns sources.ErrNotFound if the site does not have the
// posting, and the same errors as CareerPage for the site.
func (s *Source) Posting(ctx context.Context, slug, id string) (sources.Posting, error) {
	if !postingIDPattern.MatchString(id) {
		return sources.Posting{}, s.careerPageError(slug, errInvalidPostingID)
	}

	var payload json.RawMessage

	err := s.get(ctx, slug, "/"+id, "", &payload)
	if errors.Is(err, sources.ErrNotFound) {
		return sources.Posting{}, s.careerPageError(slug, fmt.Errorf("posting %s: %w", id, sources.ErrNotFound))
	}

	if err != nil {
		return sources.Posting{}, err
	}

	posting, err := postingFrom(payload)
	if err != nil {
		return sources.Posting{}, s.careerPageError(slug, err)
	}

	return posting, nil
}

// PostingIDFromURL finds the site slug and the posting ID in the URL of a posting on a job site of the instance or of
// its application form.
func (s *Source) PostingIDFromURL(u *url.URL) (slug, id string, ok bool) {
	if !strings.EqualFold(u.Hostname(), s.instance.JobsHost) {
		return "", "", false
	}

	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segments) < 2 {
		return "", "", false
	}

	slug, id = segments[0], segments[1]

	return slug, id, slugPattern.MatchString(slug) && postingIDPattern.MatchString(id)
}

// SlugFromURL finds the site slug in the URL of a job site of the instance or of a posting on it.
func (s *Source) SlugFromURL(u *url.URL) (string, bool) {
	if !strings.EqualFold(u.Hostname(), s.instance.JobsHost) {
		return "", false
	}

	slug, _, _ := strings.Cut(strings.Trim(u.Path, "/"), "/")

	return slug, slugPattern.MatchString(slug)
}

func (s *Source) get(ctx context.Context, slug, path, query string, target any) error {
	if !slugPattern.MatchString(slug) {
		return s.careerPageError(slug, errInvalidSlug)
	}

	address := s.instance.APIURL + "/" + slug + path + "?mode=json" + query
	if err := httpjson.Get(ctx, s.client, address, s.userAgent, target); err != nil {
		return s.careerPageError(slug, err)
	}

	return nil
}

func (s *Source) careerPageError(slug string, err error) error {
	return fmt.Errorf("%s career page %q: %w", s.instance.Name, slug, err)
}

type postingPayload struct {
	ID            string `json:"id"`
	Text          string `json:"text"`
	HostedURL     string `json:"hostedUrl"`
	CreatedAt     int64  `json:"createdAt"`
	WorkplaceType string `json:"workplaceType"`
	Categories    struct {
		Location     string   `json:"location"`
		AllLocations []string `json:"allLocations"`
	} `json:"categories"`
	Description string `json:"description"`
	Lists       []struct {
		Text    string `json:"text"`
		Content string `json:"content"`
	} `json:"lists"`
	Additional string `json:"additional"`
}

func postingFrom(payload json.RawMessage) (sources.Posting, error) {
	var posting postingPayload
	if err := json.Unmarshal(payload, &posting); err != nil {
		return sources.Posting{}, fmt.Errorf("read a posting: %w", err)
	}

	if posting.ID == "" {
		return sources.Posting{}, errors.New("a posting has no ID")
	}

	locations := append([]string{posting.Categories.Location}, posting.Categories.AllLocations...)
	location := sources.JoinLocations(locations...)

	return sources.Posting{
		ExternalID:  posting.ID,
		URL:         posting.HostedURL,
		Title:       strings.TrimSpace(posting.Text),
		Location:    location,
		Workplace:   workplaceFrom(posting.WorkplaceType, location),
		Description: htmltext.PlainText(posting.descriptionHTML()),
		PostedAt:    createdAt(posting.CreatedAt),
		Payload:     payload,
	}, nil
}

// descriptionHTML joins the parts of the posting in the order of the hosted page: the description, the lists, such as
// the requirements, and the closing text.
func (p postingPayload) descriptionHTML() string {
	var builder strings.Builder

	builder.WriteString(p.Description)

	for _, list := range p.Lists {
		fmt.Fprintf(&builder, "<h3>%s</h3><ul>%s</ul>", html.EscapeString(list.Text), list.Content)
	}

	builder.WriteString(p.Additional)

	return builder.String()
}

// workplaceFrom also takes "on-site", the value in the documentation of the API, because the API sends "onsite".
func workplaceFrom(workplaceType, location string) sources.Workplace {
	switch workplaceType {
	case "remote":
		return sources.WorkplaceRemote
	case "hybrid":
		return sources.WorkplaceHybrid
	case "onsite", "on-site":
		return sources.WorkplaceOnsite
	default:
		return sources.WorkplaceFromLocation(location)
	}
}

func createdAt(milliseconds int64) time.Time {
	if milliseconds <= 0 {
		return time.Time{}
	}

	return time.UnixMilli(milliseconds).UTC()
}
