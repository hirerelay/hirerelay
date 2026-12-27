// SPDX-License-Identifier: AGPL-3.0-only

package testsupport

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/hirerelay/hirerelay/sources"
)

// FakeAggregator is an aggregator with its postings in memory. It records the queries of each read. A failure repeats
// for the number of reads that FailFor gives.
type FakeAggregator struct {
	mu          sync.Mutex
	name        string
	minInterval time.Duration
	postings    []sources.Posting
	failure     error
	failsTo     int
	reads       [][]string
}

func NewFakeAggregator(name string, minInterval time.Duration, postings ...sources.Posting) *FakeAggregator {
	return &FakeAggregator{name: name, minInterval: minInterval, postings: postings}
}

func (f *FakeAggregator) FailFor(err error, reads int) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.failure = err
	f.failsTo = len(f.reads) + reads
}

// Reads gives the queries of each read in their order.
func (f *FakeAggregator) Reads() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.reads)
}

func (f *FakeAggregator) Info() sources.Info {
	return sources.Info{Name: f.name, Kind: sources.KindAggregator, MinInterval: f.minInterval}
}

func (f *FakeAggregator) Postings(_ context.Context, queries []string) ([]sources.Posting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.reads = append(f.reads, slices.Clone(queries))

	if f.failure != nil && len(f.reads) <= f.failsTo {
		return nil, f.failure
	}

	return slices.Clone(f.postings), nil
}

// FakeAggregatorPosting gives a remote posting of the company with a URL on aggregator.example.com.
func FakeAggregatorPosting(externalID, title, company string) sources.Posting {
	return sources.Posting{
		ExternalID:  externalID,
		URL:         "https://aggregator.example.com/jobs/" + externalID,
		Title:       title,
		Company:     company,
		Location:    "Europe",
		Workplace:   sources.WorkplaceRemote,
		Description: "Work from anywhere in Europe.",
		Payload:     []byte(`{"id":"` + externalID + `"}`),
	}
}
