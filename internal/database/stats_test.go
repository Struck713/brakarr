package database

import (
	"context"
	"database/sql"
	"fmt"
	"path"
	"path/filepath"
	"testing"
	"time"

	"github.com/Struck713/brakarr/internal/media"
)

func openTest(t *testing.T) *Database {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// addFile inserts a pending AVC file of the given size.
func addFile(t *testing.T, db *Database, name string, size int64) []byte {
	t.Helper()
	hash := []byte(name)
	m := &media.Media{Hash: hash, Name: name, Path: "/media/" + name, Format: "AVC", BitDepth: "8", Size: size}
	if _, err := db.Insert(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	return hash
}

// transcode replaces a file with an HEVC output of the given size, returning the new hash.
func transcode(t *testing.T, db *Database, hash []byte, size int64) []byte {
	t.Helper()
	next := &media.Media{Hash: append([]byte("hevc-"), hash...), Format: "HEVC", BitDepth: "8", Size: size}
	if err := db.Replace(context.Background(), hash, next, nil); err != nil {
		t.Fatal(err)
	}
	return next.Hash
}

func exec(t *testing.T, db *Database, query string, args ...any) {
	t.Helper()
	if _, err := db.db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

// TestStatsSummaryExcludesMissingFiles proves library totals cover only files present on disk,
// while space saved still counts transcodes of files that later went missing, and that the
// original size adds back what each present file's transcode saved.
func TestStatsSummaryExcludesMissingFiles(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)

	transcode(t, db, addFile(t, db, "a", 1000), 400)
	addFile(t, db, "b", 500)
	gone := transcode(t, db, addFile(t, db, "c", 800), 300)
	if n, err := db.MarkMissing(ctx, [][]byte{gone}); err != nil || n != 1 {
		t.Fatalf("mark missing: n=%d err=%v", n, err)
	}

	s, err := db.StatsSummary(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := media.StatsSummary{
		FileCount: 2, TotalSize: 900, OriginalSize: 1500, HEVCCount: 1, HEVCSize: 400,
		PendingCount: 1, PendingSize: 500, MissingCount: 1,
		Transcoded: 2, SpaceSaved: 1100,
	}
	if s.AvgRatio == nil || fmt.Sprintf("%.4f", *s.AvgRatio) != fmt.Sprintf("%.4f", (0.4+0.375)/2) {
		t.Errorf("avg ratio = %v, want %.4f", s.AvgRatio, (0.4+0.375)/2)
	}
	if s.AvgVMAF != nil {
		t.Errorf("avg VMAF = %v, want nil when no job measured it", *s.AvgVMAF)
	}
	s.AvgRatio, s.AvgVMAF = nil, nil
	if s != want {
		t.Errorf("summary = %+v, want %+v", s, want)
	}
}

// TestMissingFilesLeaveQueueAndPaths proves a missing file is not claimed or listed as present,
// that running files are never listed (their path may briefly vanish), and that MarkPresent
// and Relocate both bring a missing file back.
func TestMissingFilesLeaveQueueAndPaths(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	a := addFile(t, db, "a", 100)
	b := addFile(t, db, "b", 100)
	running := addFile(t, db, "running", 100)
	exec(t, db, `UPDATE files SET status = 'running' WHERE hash = ?`, running)

	if _, err := db.MarkMissing(ctx, [][]byte{a, b}); err != nil {
		t.Fatal(err)
	}
	if n, _ := db.MarkMissing(ctx, [][]byte{a}); n != 0 {
		t.Errorf("re-marking a missing file counted %d, want 0", n)
	}
	if m, err := db.ClaimNext(ctx); err != nil || m != nil {
		t.Fatalf("claimed %v (err %v), want nothing while every pending file is missing", m, err)
	}
	if paths, _ := db.ListPaths(ctx); len(paths) != 0 {
		t.Errorf("listed %d paths, want 0", len(paths))
	}

	if err := db.MarkPresent(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := db.Relocate(ctx, b, "/media/moved/b", "b"); err != nil {
		t.Fatal(err)
	}
	paths, err := db.ListPaths(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 {
		t.Errorf("listed %v, want a and b present again", paths)
	}
	if m, _ := db.ClaimNext(ctx); m == nil || m.MissingAt != nil {
		t.Errorf("claimed %+v, want a present file", m)
	}
}

// TestRecordSnapshotKeepsOneRowPerDay proves repeated snapshots on one day replace each other
// with the latest totals, and that missing files are left out.
func TestRecordSnapshotKeepsOneRowPerDay(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	a := addFile(t, db, "a", 1000)
	gone := addFile(t, db, "gone", 50)
	if _, err := db.MarkMissing(ctx, [][]byte{gone}); err != nil {
		t.Fatal(err)
	}

	if err := db.RecordSnapshot(ctx); err != nil {
		t.Fatal(err)
	}
	transcode(t, db, a, 600)
	if err := db.RecordSnapshot(ctx); err != nil {
		t.Fatal(err)
	}

	snaps, err := db.Snapshots(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 1 {
		t.Fatalf("got %d snapshots, want 1", len(snaps))
	}
	s := snaps[0]
	if s.Day != time.Now().Format(time.DateOnly) || s.FileCount != 1 || s.TotalSize != 600 ||
		s.OriginalSize != 1000 || s.HEVCCount != 1 {
		t.Errorf("snapshot = %+v, want today with 1 HEVC file of 600 bytes, originally 1000", s)
	}
}

// TestSavingsByBucket proves savings group by local day or by Monday-start week, skip jobs
// before the range and jobs that were not completed.
func TestSavingsByBucket(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)

	monday := time.Date(2026, 11, 23, 12, 0, 0, 0, time.Local)
	finish := func(name string, at time.Time, saved int64) {
		hash := transcode(t, db, addFile(t, db, name, 1000), 1000-saved)
		exec(t, db, `UPDATE history SET finished_at = ? WHERE files_hash = ?`, at.Unix(), hash)
	}
	finish("early", monday.AddDate(0, 0, -14), 999)
	finish("mon", monday, 100)
	finish("wed", monday.AddDate(0, 0, 2), 200)
	finish("next-sun", monday.AddDate(0, 0, 6), 300)
	finish("next-mon", monday.AddDate(0, 0, 7), 400)
	failed := addFile(t, db, "failed", 1000)
	if err := db.Fail(ctx, failed, "boom"); err != nil {
		t.Fatal(err)
	}

	since := monday.AddDate(0, 0, -1).Unix()
	weeks, err := db.SavingsByBucket(ctx, since, media.BucketWeek)
	if err != nil {
		t.Fatal(err)
	}
	wantWeeks := []media.SavingsBucket{
		{Start: "2026-11-23", Saved: 600, Jobs: 3},
		{Start: "2026-11-30", Saved: 400, Jobs: 1},
	}
	if fmt.Sprint(weeks) != fmt.Sprint(wantWeeks) {
		t.Errorf("weeks = %v, want %v", weeks, wantWeeks)
	}

	days, err := db.SavingsByBucket(ctx, since, media.BucketDay)
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 4 || days[0].Start != "2026-11-23" || days[3].Start != "2026-11-30" {
		t.Errorf("days = %v, want 4 buckets from 2026-11-23 to 2026-11-30", days)
	}
}

// TestBackfillRebuildsPastSnapshots proves migration 006 fills one snapshot per day from the
// first known file up to yesterday, counting each file from the day it was found, at its
// original size until its transcode finished.
func TestBackfillRebuildsPastSnapshots(t *testing.T) {
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "old.db")+"?_foreign_keys=on")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	// Build the schema as it stood before statistics existed.
	for _, name := range []string{"001-initial.sql", "002-files-change.sql", "003-deferred.sql",
		"004-history-table.sql", "005-skip-kind.sql"} {
		content, err := migrationFS.ReadFile(path.Join("migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(content)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := db.Exec(`PRAGMA user_version = 5`); err != nil {
		t.Fatal(err)
	}

	today := time.Now()
	day := func(offset int) time.Time {
		return time.Date(today.Year(), today.Month(), today.Day()+offset, 12, 0, 0, 0, time.Local)
	}
	_, err = db.Exec(`
		INSERT INTO files (hash, name, path, format, bit_depth, size, duration, created_at, status) VALUES
		    (x'01', 'a', '/a', 'HEVC', '8', 400, 1, ?, 'complete'),
		    (x'02', 'b', '/b', 'AVC',  '8', 2000, 1, ?, 'pending');
		INSERT INTO history (files_hash, status, source_size, output_size, finished_at)
		    VALUES (x'01', 'complete', 1000, 400, ?);`,
		day(-4).Unix(), day(-2).Unix(), day(-1).Unix())
	if err != nil {
		t.Fatal(err)
	}

	if err := migrate(db); err != nil {
		t.Fatal(err)
	}

	rows, err := db.Query(`SELECT day, file_count, total_size, original_size, hevc_count FROM library_snapshots ORDER BY day`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var d string
		var count, total, original, hevc int64
		if err := rows.Scan(&d, &count, &total, &original, &hevc); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s %d %d %d %d", d, count, total, original, hevc))
	}
	f := func(offset int) string { return day(offset).Format(time.DateOnly) }
	want := []string{
		f(-4) + " 1 1000 1000 0", // a found, not yet transcoded
		f(-3) + " 1 1000 1000 0",
		f(-2) + " 2 3000 3000 0", // b found
		f(-1) + " 2 2400 3000 1", // a transcoded
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("snapshots:\n got %v\nwant %v", got, want)
	}
}
