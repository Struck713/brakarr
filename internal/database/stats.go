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
