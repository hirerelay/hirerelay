// SPDX-License-Identifier: AGPL-3.0-only

package domain

import "time"

// Board is the job board of one company on an applicant tracking system. The watchlist is the list of boards, and a
// search fetches each of them.
type Board struct {
	ID         int64
	Source     string
	Slug       string
	Company    string
	AddedAt    time.Time
	FetchedAt  time.Time
	FetchError string
}

// NewBoard makes a board that is not saved yet. A board without a company name uses its slug as the name, so that
// Company is never empty.
func NewBoard(source, slug, company string) Board {
	if company == "" {
		company = slug
	}

	return Board{Source: source, Slug: slug, Company: company}
}

// String gives the board as the user writes it: "greenhouse:acme".
func (b Board) String() string {
	return b.Source + ":" + b.Slug
}

// WithBoard gives the job as a job of board b: the source of the board, and the company of the board if the job has
// none.
func (j Job) WithBoard(b Board) Job {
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

// BoardSync counts what one complete fetch of a board changed.
type BoardSync struct {
	Found  int
	New    int
	Closed int
}
