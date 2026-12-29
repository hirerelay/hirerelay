-- SPDX-License-Identifier: AGPL-3.0-only

CREATE TABLE applications (
    id                 INTEGER PRIMARY KEY,
    job_id             INTEGER NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    profile_version_id INTEGER REFERENCES profile_versions (id) ON DELETE SET NULL,
    channel            TEXT NOT NULL
                       CHECK (channel IN ('email', 'career_page', 'linkedin', 'aggregator', 'other')),
    recipient          TEXT NOT NULL DEFAULT '',
    cv                 TEXT NOT NULL DEFAULT '',
    letter             TEXT NOT NULL DEFAULT '',
    created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    sent_at            TEXT
) STRICT;

CREATE INDEX applications_by_job ON applications (job_id, created_at);
