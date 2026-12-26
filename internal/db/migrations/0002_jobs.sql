-- SPDX-License-Identifier: AGPL-3.0-only

CREATE TABLE jobs (
    id                INTEGER PRIMARY KEY,
    source            TEXT NOT NULL,
    external_id       TEXT NOT NULL,
    url               TEXT NOT NULL,
    title             TEXT NOT NULL,
    company           TEXT NOT NULL,
    location          TEXT NOT NULL DEFAULT '',
    workplace         TEXT NOT NULL DEFAULT 'unknown'
                      CHECK (workplace IN ('remote', 'hybrid', 'onsite', 'unknown')),
    description       TEXT NOT NULL DEFAULT '',
    posted_at         TEXT,
    first_seen_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    last_seen_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    closed_at         TEXT,
    status            TEXT NOT NULL DEFAULT 'new'
                      CHECK (status IN ('new', 'shortlisted', 'applied', 'contacted', 'replied',
                                        'interviewing', 'offer', 'rejected', 'dismissed')),
    status_changed_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    raw_payload       TEXT NOT NULL DEFAULT '',
    UNIQUE (source, external_id)
) STRICT;

CREATE INDEX jobs_by_status ON jobs (status, last_seen_at);

CREATE TABLE job_status_changes (
    id          INTEGER PRIMARY KEY,
    job_id      INTEGER NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    from_status TEXT NOT NULL,
    to_status   TEXT NOT NULL,
    changed_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

CREATE INDEX job_status_changes_by_job ON job_status_changes (job_id, changed_at);

CREATE TABLE job_notes (
    id         INTEGER PRIMARY KEY,
    job_id     INTEGER NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    body       TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

CREATE INDEX job_notes_by_job ON job_notes (job_id, created_at);

CREATE VIRTUAL TABLE jobs_fts USING fts5 (
    title, company, location, description,
    content = 'jobs',
    content_rowid = 'id',
    tokenize = 'unicode61 remove_diacritics 2'
);

CREATE TRIGGER jobs_fts_after_insert AFTER INSERT ON jobs BEGIN
    INSERT INTO jobs_fts (rowid, title, company, location, description)
    VALUES (new.id, new.title, new.company, new.location, new.description);
END;

CREATE TRIGGER jobs_fts_after_delete AFTER DELETE ON jobs BEGIN
    INSERT INTO jobs_fts (jobs_fts, rowid, title, company, location, description)
    VALUES ('delete', old.id, old.title, old.company, old.location, old.description);
END;

CREATE TRIGGER jobs_fts_after_update AFTER UPDATE OF title, company, location, description ON jobs BEGIN
    INSERT INTO jobs_fts (jobs_fts, rowid, title, company, location, description)
    VALUES ('delete', old.id, old.title, old.company, old.location, old.description);
    INSERT INTO jobs_fts (rowid, title, company, location, description)
    VALUES (new.id, new.title, new.company, new.location, new.description);
END;
