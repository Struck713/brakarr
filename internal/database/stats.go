package database

import (
	"context"

	"github.com/Struck713/brakarr/internal/media"
)

// RecordSnapshot stores the library's current totals as today's snapshot, replacing any
// snapshot already taken today. Files missing from disk are left out.
func (d *Database) RecordSnapshot(ctx context.Context) error {
	_, err := d.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO library_snapshots (day, taken_at, file_count, total_size, original_size, hevc_count)
		SELECT date('now', 'localtime'), unixepoch(),
		       COUNT(*),
		       COALESCE(SUM(f.size), 0),
		       COALESCE(SUM(COALESCE(
		           (SELECT source_size FROM history
		            WHERE files_hash = f.hash AND status = 'complete' ORDER BY id LIMIT 1),
		           f.size)), 0),
		       COALESCE(SUM(lower(f.format) = 'hevc'), 0)
		FROM files f
		WHERE f.missing_at IS NULL`)
	return err
}

// Snapshots returns the snapshots taken at or after since (unix seconds), oldest first.
func (d *Database) Snapshots(ctx context.Context, since int64) ([]media.Snapshot, error) {
	rows, err := d.db.QueryContext(ctx, `
		SELECT day, taken_at, file_count, total_size, original_size, hevc_count
		FROM library_snapshots
		WHERE taken_at >= ?
		ORDER BY day`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []media.Snapshot{}
	for rows.Next() {
		var s media.Snapshot
		if err := rows.Scan(&s.Day, &s.TakenAt, &s.FileCount, &s.TotalSize, &s.OriginalSize, &s.HEVCCount); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// StatsSummary returns the headline library and transcoding totals.
func (d *Database) StatsSummary(ctx context.Context) (media.StatsSummary, error) {
	var s media.StatsSummary
	err := d.db.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(f.size), 0),
		       COALESCE(SUM(COALESCE(
		           (SELECT source_size FROM history
		            WHERE files_hash = f.hash AND status = 'complete' ORDER BY id LIMIT 1),
		           f.size)), 0),
		       COALESCE(SUM(lower(f.format) = 'hevc'), 0),
		       COALESCE(SUM(CASE WHEN lower(f.format) = 'hevc' THEN f.size ELSE 0 END), 0),
		       COALESCE(SUM(f.status = 'pending'), 0),
		       COALESCE(SUM(CASE WHEN f.status = 'pending' THEN f.size ELSE 0 END), 0),
		       (SELECT COUNT(*) FROM files WHERE missing_at IS NOT NULL)
		FROM files f
		WHERE f.missing_at IS NULL`).Scan(&s.FileCount, &s.TotalSize, &s.OriginalSize, &s.HEVCCount,
		&s.HEVCSize, &s.PendingCount, &s.PendingSize, &s.MissingCount)
	if err != nil {
		return s, err
	}
	err = d.db.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(source_size - output_size), 0),
		       AVG(CASE WHEN source_size > 0 THEN CAST(output_size AS REAL) / source_size END),
		       AVG(vmaf)
		FROM history
		WHERE status = 'complete' AND output_size IS NOT NULL`).Scan(&s.Transcoded, &s.SpaceSaved, &s.AvgRatio, &s.AvgVMAF)
	return s, err
}

// SavingsByBucket returns the space saved by jobs completed at or after since (unix seconds),
// grouped by local day or by week starting Monday, oldest first. Empty buckets are left out.
func (d *Database) SavingsByBucket(ctx context.Context, since int64, bucket string) ([]media.SavingsBucket, error) {
	start := `date(finished_at, 'unixepoch', 'localtime')`
	if bucket == media.BucketWeek {
		start = `date(finished_at, 'unixepoch', 'localtime', '-6 days', 'weekday 1')`
	}
	rows, err := d.db.QueryContext(ctx, `
		SELECT `+start+` AS bucket, SUM(source_size - output_size), COUNT(*)
		FROM history
		WHERE status = 'complete' AND output_size IS NOT NULL AND finished_at >= ?
		GROUP BY bucket
		ORDER BY bucket`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []media.SavingsBucket{}
	for rows.Next() {
		var b media.SavingsBucket
		if err := rows.Scan(&b.Start, &b.Saved, &b.Jobs); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// FormatBreakdown groups the files present on disk by video format, largest first.
func (d *Database) FormatBreakdown(ctx context.Context) ([]media.Breakdown, error) {
	return d.breakdown(ctx, `
		SELECT format, '', '', COUNT(*), SUM(size)
		FROM files WHERE missing_at IS NULL
		GROUP BY format
		ORDER BY SUM(size) DESC`)
}

// StatusBreakdown groups the files present on disk by status and skip reason, most first.
func (d *Database) StatusBreakdown(ctx context.Context) ([]media.Breakdown, error) {
	return d.breakdown(ctx, `
		SELECT '', status, skip_kind, COUNT(*), SUM(size)
		FROM files WHERE missing_at IS NULL
		GROUP BY status, skip_kind
		ORDER BY COUNT(*) DESC`)
}

// breakdown runs a query selecting format, status, skip kind, count and size.
func (d *Database) breakdown(ctx context.Context, query string) ([]media.Breakdown, error) {
	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []media.Breakdown{}
	for rows.Next() {
		var b media.Breakdown
		if err := rows.Scan(&b.Format, &b.Status, &b.SkipKind, &b.Count, &b.Size); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// TopSavings returns the completed jobs that saved the most space, largest first.
func (d *Database) TopSavings(ctx context.Context, limit int) ([]media.TopSaving, error) {
	rows, err := d.db.QueryContext(ctx, `
		SELECT f.name, f.path, h.source_size, h.output_size, COALESCE(h.finished_at, h.created_at)
		FROM history h
		JOIN files f ON f.hash = h.files_hash
		WHERE h.status = 'complete' AND h.output_size IS NOT NULL
		ORDER BY h.source_size - h.output_size DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []media.TopSaving{}
	for rows.Next() {
		var t media.TopSaving
		if err := rows.Scan(&t.Name, &t.Path, &t.SourceSize, &t.OutputSize, &t.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
