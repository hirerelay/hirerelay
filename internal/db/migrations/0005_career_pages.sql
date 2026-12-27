-- SPDX-License-Identifier: AGPL-3.0-only

ALTER TABLE boards RENAME TO career_pages;

ALTER TABLE jobs RENAME COLUMN board_id TO career_page_id;

DROP INDEX jobs_by_board;

CREATE INDEX jobs_by_career_page ON jobs (career_page_id);
