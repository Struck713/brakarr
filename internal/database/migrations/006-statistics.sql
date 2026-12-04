-- When a file was first found missing from disk; NULL while it is present. Missing files keep
-- their rows (and history) but are left out of library totals and the queue.
ALTER TABLE files ADD COLUMN missing_at INTEGER;

-- One row per local day describing the library as it stood at the end of that day.
CREATE TABLE library_snapshots (
    day TEXT PRIMARY KEY NOT NULL,     -- 'YYYY-MM-DD', local time
    taken_at INTEGER NOT NULL,         -- unix seconds
    file_count INTEGER NOT NULL,
    total_size INTEGER NOT NULL,       -- bytes on disk
    original_size INTEGER NOT NULL,    -- bytes had nothing been transcoded
    hevc_count INTEGER NOT NULL
) WITHOUT ROWID;

-- Backfill one snapshot per day from the first known file up to yesterday. Each file counts
-- from the day it was found, at its pre-transcode size until its transcode finished. Files
-- deleted before missing files were tracked are gone, so this is an approximation.
WITH RECURSIVE
    bounds AS (
        SELECT date(MIN(created_at), 'unixepoch', 'localtime') AS first,
               date('now', 'localtime', '-1 day') AS last
        FROM files
    ),
    days(day) AS (
        SELECT first FROM bounds WHERE first IS NOT NULL AND first <= last
        UNION ALL
        SELECT date(day, '+1 day') FROM days, bounds WHERE day < bounds.last
    ),
    day_ends AS (
        SELECT day, unixepoch(day, '+1 day', 'utc') - 1 AS ends_at FROM days
    ),
    transcoded AS (
        SELECT h.files_hash AS hash, h.finished_at, h.source_size
        FROM history h
        WHERE h.id = (SELECT MIN(id) FROM history WHERE files_hash = h.files_hash AND status = 'complete')
    )
INSERT INTO library_snapshots (day, taken_at, file_count, total_size, original_size, hevc_count)
SELECT d.day, d.ends_at,
       COUNT(*),
       SUM(CASE WHEN t.finished_at > d.ends_at THEN t.source_size ELSE f.size END),
       SUM(COALESCE(t.source_size, f.size)),
       SUM(lower(f.format) = 'hevc' AND (t.finished_at IS NULL OR t.finished_at <= d.ends_at))
FROM day_ends d
JOIN files f ON f.created_at <= d.ends_at
LEFT JOIN transcoded t ON t.hash = f.hash
GROUP BY d.day;
