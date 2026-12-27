// SPDX-License-Identifier: AGPL-3.0-only

package domain

import "time"

// CareerPage is the career page of one company on an applicant tracking system. The watchlist is the list of career
// pages, and a search fetches each of them.
type CareerPage struct {
	ID         int64
	Source     string
	Slug       string
	Company    string
	AddedAt    time.Time
	FetchedAt  time.Time
	FetchError string
}

// NewCareerPage makes a career page that is not saved yet. A career page without a company name uses its slug as the
// name, so that Company is never empty.
func NewCareerPage(source, slug, company string) CareerPage {
	if company == "" {
		company = slug
	}

	return CareerPage{Source: source, Slug: slug, Company: company}
}

// String gives the career page as the user writes it: "greenhouse:acme".
func (b CareerPage) String() string {
	return b.Source + ":" + b.Slug
}

// WithCareerPage gives the job as a job of career page b: the source of the career page, and the company of the career
// page if the job has none.
func (j Job) WithCareerPage(b CareerPage) Job {
	j.Source = b.Source
	if j.Company == "" {
		j.Company = b.Company
	}

	return j
}

// FetchedJob is a job from a source with the payload that the source gave for it.
type FetchedJob struct {
	Job     Job
	Payload string
}

// CareerPageSync counts what one complete fetch of a career page changed.
type CareerPageSync struct {
	Found  int
	New    int
	Closed int
}
