-- SPDX-License-Identifier: AGPL-3.0-only

CREATE TABLE aggregators (
    source     TEXT PRIMARY KEY,
    fetched_at TEXT NOT NULL
) STRICT;
