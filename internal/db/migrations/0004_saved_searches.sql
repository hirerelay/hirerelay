-- SPDX-License-Identifier: AGPL-3.0-only

CREATE TABLE saved_searches (
    id                 INTEGER PRIMARY KEY,
    name               TEXT NOT NULL COLLATE NOCASE UNIQUE CHECK (name <> ''),
    titles             TEXT NOT NULL DEFAULT '[]' CHECK (json_type(titles) = 'array'),
    keywords           TEXT NOT NULL DEFAULT '[]' CHECK (json_type(keywords) = 'array'),
    keyword_match      TEXT NOT NULL DEFAULT 'any' CHECK (keyword_match IN ('any', 'all')),
    exclusions         TEXT NOT NULL DEFAULT '[]' CHECK (json_type(exclusions) = 'array'),
    locations          TEXT NOT NULL DEFAULT '[]' CHECK (json_type(locations) = 'array'),
    workplaces         TEXT NOT NULL DEFAULT '[]' CHECK (json_type(workplaces) = 'array'),
    seniority          TEXT NOT NULL DEFAULT '[]' CHECK (json_type(seniority) = 'array'),
    relocation         INTEGER NOT NULL DEFAULT 0 CHECK (relocation IN (0, 1)),
    posted_within_days INTEGER NOT NULL DEFAULT 0 CHECK (posted_within_days >= 0),
    created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;
