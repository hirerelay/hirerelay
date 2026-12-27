// SPDX-License-Identifier: AGPL-3.0-only

package domain

import "time"

// Aggregator is a job site with the postings of many companies in one feed, such as Remote OK. MinInterval is the
// shortest time between two reads that the terms of the aggregator ask for.
type Aggregator struct {
	Name        string
	MinInterval time.Duration
}

// AggregatorFetch tells when hirerelay last read an aggregator without an error. Recent tells that this read is within
// the minimum interval of the aggregator, so a search must not read the aggregator again yet.
type AggregatorFetch struct {
	FetchedAt time.Time
	Recent    bool
}

// SearchQueries gives the queries for the aggregators that can search: the titles of the saved searches, and the
// keywords of each search without titles. Each query comes once, in the order of the searches.
func SearchQueries(searches []SavedSearch) []string {
	queries := make([]string, 0)
	seen := make(map[string]bool)

	for _, search := range searches {
		phrases := search.Criteria.Titles
		if len(phrases) == 0 {
			phrases = search.Criteria.Keywords
		}

		for _, phrase := range phrases {
			if words := wordText(phrase); words != "" && !seen[words] {
				seen[words] = true
				queries = append(queries, phrase)
			}
		}
	}

	return queries
}

// MatchingAny gives the fetched jobs that meet the conditions of at least one saved search, in their order. Like
// JobCriteria.Matches, it does not check PostedWithinDays.
func MatchingAny(searches []SavedSearch, fetched []FetchedJob) []FetchedJob {
	matching := make([]FetchedJob, 0)

	for _, candidate := range fetched {
		for _, search := range searches {
			if search.Criteria.Matches(candidate.Job) {
				matching = append(matching, candidate)
				break
			}
		}
	}

	return matching
}
