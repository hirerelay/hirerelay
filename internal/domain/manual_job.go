// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// ManualSource is the source of the jobs that the user adds by hand.
const ManualSource = "manual"

var (
	ErrNoJobTitle = errors.New("give the title of the job")
	ErrNoJobText  = errors.New("give the URL of the posting, its text, or both")
	ErrInvalidURL = errors.New("give a URL that starts with http:// or https://, has a host and has no user name")
)

var trackingParameters = []string{"fbclid", "gclid", "lipi", "mc_cid", "mc_eid", "refid", "trackingid", "trk"}

var linkedInJobIDPattern = regexp.MustCompile(`(\d{6,})/?$`)

// ManualJob is a job that the user adds by hand: a posting on a site that hirerelay cannot read, or the text of a post.
type ManualJob struct {
	URL         string
	Title       string
	Company     string
	Location    string
	Workplace   Workplace
	Description string
}

// Job makes the job to save. Its external ID is the canonical URL or, without a URL, a hash of the description, so
// that the same posting added again is the same job.
func (m ManualJob) Job() (Job, error) {
	title := strings.TrimSpace(m.Title)
	if title == "" {
		return Job{}, ErrNoJobTitle
	}

	job := Job{
		Source:      ManualSource,
		Title:       title,
		Company:     strings.TrimSpace(m.Company),
		Location:    strings.TrimSpace(m.Location),
		Workplace:   m.Workplace,
		Description: strings.TrimSpace(m.Description),
	}

	if job.Workplace == "" {
		job.Workplace = WorkplaceUnknown
	}

	switch {
	case strings.TrimSpace(m.URL) != "":
		canonical, err := CanonicalURL(m.URL)
		if err != nil {
			return Job{}, err
		}

		job.URL = canonical.String()
		job.ExternalID = job.URL
	case job.Description != "":
		job.ExternalID = textID(job.Description)
	default:
		return Job{}, ErrNoJobText
	}

	return job, nil
}

func textID(text string) string {
	sum := sha256.Sum256([]byte(strings.Join(strings.Fields(text), " ")))
	return "text:" + hex.EncodeToString(sum[:16])
}

// CanonicalURL gives one form of the URL of a posting, so that the same posting has the same URL each time: a lowercase
// host, no fragment, no tracking parameters and no slash at the end. A LinkedIn job becomes
// https://www.linkedin.com/jobs/view/<id>. A URL without a scheme gets https://. A URL with a user name is refused,
// because a posting does not need one and a user name can hide the real host.
func CanonicalURL(address string) (*url.URL, error) {
	address = strings.TrimSpace(address)
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}

	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return nil, fmt.Errorf("%w: %q", ErrInvalidURL, address)
	}

	u.Host = strings.ToLower(u.Host)
	u.Fragment, u.RawFragment = "", ""

	if id := linkedInJobID(u); id != "" {
		return &url.URL{Scheme: "https", Host: "www.linkedin.com", Path: "/jobs/view/" + id}, nil
	}

	query := u.Query()
	for key := range query {
		if isTrackingParameter(key) {
			query.Del(key)
		}
	}

	u.RawQuery = query.Encode()

	if len(u.Path) > 1 {
		u.Path = strings.TrimRight(u.Path, "/")
		u.RawPath = ""
	}

	return u, nil
}

// linkedInJobID finds the job in a LinkedIn URL: /jobs/view/<id>, /jobs/view/<title>-<id>, or a search page with the
// currentJobId parameter.
func linkedInJobID(u *url.URL) string {
	host := u.Hostname()
	if host != "linkedin.com" && !strings.HasSuffix(host, ".linkedin.com") {
		return ""
	}

	if id := u.Query().Get("currentJobId"); id != "" && linkedInJobIDPattern.MatchString(id) {
		return id
	}

	if !strings.HasPrefix(u.Path, "/jobs/view/") {
		return ""
	}

	if match := linkedInJobIDPattern.FindStringSubmatch(u.Path); match != nil {
		return match[1]
	}

	return ""
}

func isTrackingParameter(key string) bool {
	key = strings.ToLower(key)
	return strings.HasPrefix(key, "utm_") || slices.Contains(trackingParameters, key)
}
