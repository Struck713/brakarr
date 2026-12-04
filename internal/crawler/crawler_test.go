package crawler

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Struck713/brakarr/internal/media"
)

// fakeStore keeps files in memory and records the missing-file and snapshot calls.
type fakeStore struct {
	files     map[string]*media.Media // by hash
	missing   [][]byte
	present   [][]byte
	snapshots int
}

func newFakeStore(known ...*media.Media) *fakeStore {
	s := &fakeStore{files: map[string]*media.Media{}}
	for _, m := range known {
		s.files[string(m.Hash)] = m
	}
	return s
}

func (s *fakeStore) Get(_ context.Context, hash []byte) (*media.Media, error) {
	return s.files[string(hash)], nil
}

func (s *fakeStore) Insert(_ context.Context, m *media.Media) (bool, error) {
	if _, ok := s.files[string(m.Hash)]; ok {
		return false, nil
	}
	s.files[string(m.Hash)] = m
	return true, nil
}

func (s *fakeStore) Relocate(_ context.Context, hash []byte, path, name string) error {
	m := s.files[string(hash)]
	m.Path, m.Name, m.MissingAt = path, name, nil
	return nil
}

func (s *fakeStore) Undefer(context.Context, []byte) (bool, error) { return false, nil }

func (s *fakeStore) ListPaths(context.Context) ([]media.PathRef, error) {
	var out []media.PathRef
	for _, m := range s.files {
		if m.MissingAt == nil && m.Status != media.StatusRunning {
			out = append(out, media.PathRef{Hash: m.Hash, Path: m.Path})
		}
	}
	return out, nil
}

func (s *fakeStore) MarkMissing(_ context.Context, hashes [][]byte) (int, error) {
	s.missing = append(s.missing, hashes...)
	return len(hashes), nil
}

func (s *fakeStore) MarkPresent(_ context.Context, hash []byte) error {
	s.present = append(s.present, hash)
	return nil
}

func (s *fakeStore) RecordSnapshot(context.Context) error {
	s.snapshots++
	return nil
}

// newTestCrawler crawls root, hashing each file by its path and probing it as AVC.
func newTestCrawler(store Store, root string) *Crawler {
	c := New(store, Options{Root: root, Extensions: []string{".mkv"}})
	c.hash = func(path string) ([]byte, error) { return []byte(path), nil }
	c.probe = func(path string, hash []byte) (*media.Media, error) {
		return &media.Media{Hash: hash, Path: path, Name: filepath.Base(path), Format: "AVC"}, nil
	}
	c.now = func() time.Time { return time.Now().Add(time.Hour) }
	return c
}

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func known(path string) *media.Media {
	return &media.Media{Hash: []byte(path), Path: path, Name: filepath.Base(path), Status: media.StatusComplete}
}

func hashes(hs [][]byte) []string {
	var out []string
	for _, h := range hs {
		out = append(out, string(h))
	}
	slices.Sort(out)
	return out
}

// TestScanMarksFilesMissing proves a complete scan flags known files whose paths it did not
// find, leaves running files and files still on disk alone, and records a snapshot.
func TestScanMarksFilesMissing(t *testing.T) {
	root := t.TempDir()
	here := filepath.Join(root, "here.mkv")
	gone := filepath.Join(root, "gone.mkv")
	busy := filepath.Join(root, "busy.mkv")
	touch(t, here)
	running := known(busy)
	running.Status = media.StatusRunning
	store := newFakeStore(known(here), known(gone), running)

	newTestCrawler(store, root).scan(context.Background())

	if got := hashes(store.missing); !slices.Equal(got, []string{gone}) {
		t.Errorf("marked missing %v, want only %s", got, gone)
	}
	if store.snapshots != 1 {
		t.Errorf("recorded %d snapshots, want 1", store.snapshots)
	}
}

// TestScanTreatsEmptyRootAsUnmounted proves a scan that finds no media at all marks nothing
// missing when files are known, since an unmounted share looks empty, and that a root that
// cannot be read at all marks nothing and records no snapshot.
func TestScanTreatsEmptyRootAsUnmounted(t *testing.T) {
	root := t.TempDir()
	store := newFakeStore(known(filepath.Join(root, "a.mkv")))

	newTestCrawler(store, root).scan(context.Background())
	if len(store.missing) != 0 {
		t.Errorf("empty root marked %v missing, want nothing", hashes(store.missing))
	}

	store = newFakeStore(known(filepath.Join(root, "a.mkv")))
	newTestCrawler(store, filepath.Join(root, "does-not-exist")).scan(context.Background())
	if len(store.missing) != 0 || store.snapshots != 0 {
		t.Errorf("unreadable root: marked %v missing and took %d snapshots, want neither",
			hashes(store.missing), store.snapshots)
	}
}

// TestScanFindsMissingFileAgain proves a file flagged as missing that is back at its path is
// marked present, and is not flagged missing again by the same scan.
func TestScanFindsMissingFileAgain(t *testing.T) {
	root := t.TempDir()
	back := filepath.Join(root, "back.mkv")
	touch(t, back)
	m := known(back)
	at := int64(1)
	m.MissingAt = &at
	store := newFakeStore(m)

	newTestCrawler(store, root).scan(context.Background())

	if got := hashes(store.present); !slices.Equal(got, []string{back}) {
		t.Errorf("marked present %v, want %s", got, back)
	}
	if len(store.missing) != 0 {
		t.Errorf("marked %v missing, want nothing", hashes(store.missing))
	}
}
