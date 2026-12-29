-- SPDX-License-Identifier: AGPL-3.0-only

CREATE TABLE profile_versions (
    id         INTEGER PRIMARY KEY,
    document   TEXT NOT NULL CHECK (json_type(document) = 'object'),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;
