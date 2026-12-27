// SPDX-License-Identifier: AGPL-3.0-only

// Package testsupport contains helpers for the tests of other packages. The product does not use it.
package testsupport

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"

	"github.com/hirerelay/hirerelay/sources"
)

// FakeSource is a job source with its boards in memory. Its board URLs are https://boards.example.com/<slug>. A failure
// of a board repeats for the number of calls that FailFor gives, or for every call if Fail sets it.
type FakeSource struct {
	mu       sync.Mutex
	boards   map[string]sources.Board
	postings map[string][]sources.Posting
	failures map[string]error
	failsTo  map[string]int
	calls    map[string]int
}

func NewFakeSource() *FakeSource {
	return &FakeSource{
		boards:   make(map[string]sources.Board),
		postings: make(map[string][]sources.Posting),
		failures: make(map[string]error),
		failsTo:  make(map[string]int),
		calls:    make(map[string]int),
	}
}

func (f *FakeSource) AddBoard(slug, company string, postings ...sources.Posting) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.boards[slug] = sources.Board{Slug: slug, Company: company}
	f.postings[slug] = postings
	delete(f.failures, slug)
}

func (f *FakeSource) Fail(slug string, err error) {
	f.FailFor(slug, err, -1)
}

func (f *FakeSource) FailFor(slug string, err error, calls int) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.failures[slug] = err
	f.failsTo[slug] = f.calls[slug] + calls
	if calls < 0 {
		f.failsTo[slug] = -1
	}
}

func (f *FakeSource) PostingCalls(slug string) int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.calls[slug]
}

func (f *FakeSource) Info() sources.Info {
	return sources.Info{Name: "fake", Kind: sources.KindBoard}
}

func (f *FakeSource) Board(_ context.Context, slug string) (sources.Board, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	board, ok := f.boards[slug]
	if !ok {
		return sources.Board{}, fmt.Errorf("fake board %q: %w", slug, sources.ErrNotFound)
	}

	return board, nil
}

func (f *FakeSource) Postings(_ context.Context, slug string) ([]sources.Posting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls[slug]++

	if err := f.failures[slug]; err != nil && (f.failsTo[slug] < 0 || f.calls[slug] <= f.failsTo[slug]) {
		return nil, err
	}

	if _, ok := f.boards[slug]; !ok {
		return nil, fmt.Errorf("fake board %q: %w", slug, sources.ErrNotFound)
	}

	return f.postings[slug], nil
}

func (f *FakeSource) Posting(ctx context.Context, slug, id string) (sources.Posting, error) {
	postings, err := f.Postings(ctx, slug)
	if err != nil {
		return sources.Posting{}, err
	}

	for _, posting := range postings {
		if posting.ExternalID == id {
			return posting, nil
		}
	}

	return sources.Posting{}, fmt.Errorf("fake board %q, posting %q: %w", slug, id, sources.ErrNotFound)
}

// PostingIDFromURL reads URLs such as https://boards.example.com/<slug>/jobs/<id>.
func (f *FakeSource) PostingIDFromURL(u *url.URL) (slug, id string, ok bool) {
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	if u.Hostname() != "boards.example.com" || len(segments) != 3 || segments[1] != "jobs" {
		return "", "", false
	}

	return segments[0], segments[2], true
}

func (f *FakeSource) SlugFromURL(u *url.URL) (string, bool) {
	if u.Hostname() != "boards.example.com" {
		return "", false
	}

	slug, _, _ := strings.Cut(strings.Trim(u.Path, "/"), "/")

	return slug, slug != ""
}

func FakePosting(externalID, title string) sources.Posting {
	return sources.Posting{
		ExternalID:  externalID,
		URL:         "https://boards.example.com/acme/jobs/" + externalID,
		Title:       title,
		Location:    "Berlin or Remote",
		Workplace:   sources.WorkplaceRemote,
		Description: "Build Go services.",
		Payload:     []byte(`{"id":` + externalID + `}`),
	}
}
