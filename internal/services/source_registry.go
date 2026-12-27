// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"net/url"

	"github.com/hirerelay/hirerelay/sources"
)

// sourceRegistry is the list of the job sources that this hirerelay can read. Its lookups only compare names and parse
// URLs: they send no requests.
type sourceRegistry struct {
	careerPageSources []careerPageSource
	aggregators       []aggregatorSource
}

func (r sourceRegistry) careerPageSource(name string) (careerPageSource, bool) {
	return sourceNamed(r.careerPageSources, name)
}

func (r sourceRegistry) aggregator(name string) (aggregatorSource, bool) {
	return sourceNamed(r.aggregators, name)
}

// forCareerPageURL finds the source that reads the career page of the URL, and the slug of the career page. The URL
// can also be the URL of a job on the career page.
func (r sourceRegistry) forCareerPageURL(u *url.URL) (careerPageSource, string, bool) {
	for _, source := range r.careerPageSources {
		if slug, ok := source.SlugFromURL(u); ok {
			return source, slug, true
		}
	}

	return nil, "", false
}

// forPostingURL finds the source that reads the posting of the URL, the slug of its career page and its ID.
func (r sourceRegistry) forPostingURL(u *url.URL) (careerPageSource, string, string, bool) {
	for _, source := range r.careerPageSources {
		if slug, id, ok := source.PostingIDFromURL(u); ok {
			return source, slug, id, true
		}
	}

	return nil, "", "", false
}

func (r sourceRegistry) careerPageSourceNames() []string {
	names := make([]string, len(r.careerPageSources))
	for i, source := range r.careerPageSources {
		names[i] = source.Info().Name
	}

	return names
}

func sourceNamed[S interface{ Info() sources.Info }](list []S, name string) (S, bool) {
	for _, source := range list {
		if source.Info().Name == name {
			return source, true
		}
	}

	var none S

	return none, false
}
