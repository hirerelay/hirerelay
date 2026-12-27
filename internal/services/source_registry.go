// SPDX-License-Identifier: AGPL-3.0-only

package services

import "net/url"

// sourceRegistry is the list of the job sources that this hirerelay can read. Its lookups names and parse URLs.
type sourceRegistry []jobSource

func (r sourceRegistry) named(name string) (jobSource, bool) {
	for _, source := range r {
		if source.Info().Name == name {
			return source, true
		}
	}

	return nil, false
}

// forCareerPageURL finds the source that reads the career page of the URL, and the slug of the career page. The URL
// can also be the URL of a job on the career page.
func (r sourceRegistry) forCareerPageURL(u *url.URL) (jobSource, string, bool) {
	for _, source := range r {
		if slug, ok := source.SlugFromURL(u); ok {
			return source, slug, true
		}
	}

	return nil, "", false
}

// forPostingURL finds the source that reads the posting of the URL, the slug of its career page and its ID.
func (r sourceRegistry) forPostingURL(u *url.URL) (jobSource, string, string, bool) {
	for _, source := range r {
		if slug, id, ok := source.PostingIDFromURL(u); ok {
			return source, slug, id, true
		}
	}

	return nil, "", "", false
}

func (r sourceRegistry) names() []string {
	names := make([]string, len(r))
	for i, source := range r {
		names[i] = source.Info().Name
	}

	return names
}
