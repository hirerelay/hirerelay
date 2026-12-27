// SPDX-License-Identifier: Apache-2.0

// Package sources contains the types that all job sources share. Each source is a subpackage, such as
// sources/greenhouse. A source sends one request for each call through the *http.Client of the caller and tells what
// went wrong with typed errors. The caller decides about retries and about the number of requests at the same time.
package sources

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound tells that the source has no career page with the slug.
var ErrNotFound = errors.New("not found")

// StatusError tells that the server answered with a status that the source cannot use. RetryAfter is the delay that
// the server asked for in the Retry-After header, or 0.
type StatusError struct {
	Status     int
	RetryAfter time.Duration
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("the server answered %d %s", e.Status, http.StatusText(e.Status))
}

// StatusErrorFrom reads the status and the Retry-After header of the response. It does not read the body.
func StatusErrorFrom(response *http.Response) *StatusError {
	statusErr := &StatusError{Status: response.StatusCode}

	value := response.Header.Get("Retry-After")
	if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
		statusErr.RetryAfter = time.Duration(seconds) * time.Second
	} else if at, err := http.ParseTime(value); err == nil {
		statusErr.RetryAfter = max(time.Until(at), 0)
	}

	return statusErr
}

// Kind tells what a source gives: the postings of the career page of one company, the postings of many companies that
// an aggregator finds for a query, or one posting from its URL.
type Kind string

const (
	KindCareerPage Kind = "career_page"
	KindAggregator Kind = "aggregator"
	KindPosting    Kind = "posting"
)

// Info tells the name and the kind of a source. MinInterval is the shortest time between two reads of the source that
// its terms ask for, or 0 if they ask for none.
type Info struct {
	Name        string
	Kind        Kind
	MinInterval time.Duration
}

type Workplace string

const (
	WorkplaceRemote  Workplace = "remote"
	WorkplaceHybrid  Workplace = "hybrid"
	WorkplaceOnsite  Workplace = "onsite"
	WorkplaceUnknown Workplace = "unknown"
)

// CareerPage is the career page of one company on an applicant tracking system. The slug identifies the career page in
// the URLs of the system.
type CareerPage struct {
	Slug    string
	Company string
}

// Posting is one open job as a source gives it. Description is plain text. Payload is the posting in the format of the
// source.
type Posting struct {
	ExternalID  string
	URL         string
	Title       string
	Company     string
	Location    string
	Workplace   Workplace
	Description string
	PostedAt    time.Time
	Payload     json.RawMessage
}

// WorkplaceFromLocation finds "hybrid" or "remote" in a location such as "Berlin or Remote". If the location has
// neither word, the workplace is unknown, because many career pages do not mark on-site jobs.
func WorkplaceFromLocation(location string) Workplace {
	location = strings.ToLower(location)

	switch {
	case strings.Contains(location, "hybrid"):
		return WorkplaceHybrid
	case strings.Contains(location, "remote"):
		return WorkplaceRemote
	default:
		return WorkplaceUnknown
	}
}

// JoinLocations joins the locations of a posting with "; " in their order. It skips empty locations and repeats.
func JoinLocations(locations ...string) string {
	kept := make([]string, 0, len(locations))

	for _, location := range locations {
		location = strings.TrimSpace(location)
		if location != "" && !slices.Contains(kept, location) {
			kept = append(kept, location)
		}
	}

	return strings.Join(kept, "; ")
}
