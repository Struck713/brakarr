package media

// Snapshot describes the library as it stood on one local day.
type Snapshot struct {
	Day          string // YYYY-MM-DD, local time
	TakenAt      int64  // unix seconds
	FileCount    int64
	TotalSize    int64 // bytes on disk
	OriginalSize int64 // bytes had nothing been transcoded
	HEVCCount    int64
}

// Saved is the space transcoding has saved in the snapshot's library.
func (s Snapshot) Saved() int64 { return s.OriginalSize - s.TotalSize }
