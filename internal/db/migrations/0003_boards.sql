-- SPDX-License-Identifier: AGPL-3.0-only

CREATE TABLE boards (
    id          INTEGER PRIMARY KEY,
    source      TEXT NOT NULL,
    slug        TEXT NOT NULL,
    company     TEXT NOT NULL,
    added_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    fetched_at  TEXT,
    fetch_error TEXT NOT NULL DEFAULT '',
    UNIQUE (source, slug)
) STRICT;

ALTER TABLE jobs ADD COLUMN board_id INTEGER REFERENCES boards (id) ON DELETE SET NULL;

CREATE INDEX jobs_by_board ON jobs (board_id);
