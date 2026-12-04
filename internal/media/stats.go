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

// StatsSummary holds the headline library and transcoding totals. Library figures cover files
// present on disk; transcoding figures cover every completed job, including ones whose file
// has since gone missing, since that space was saved at the time.
type StatsSummary struct {
	FileCount    int64
	TotalSize    int64 // bytes
	OriginalSize int64 // bytes had nothing present been transcoded
	HEVCCount    int64
	HEVCSize     int64 // bytes
	PendingCount int64
	PendingSize  int64 // bytes
	MissingCount int64

	Transcoded int64    // completed jobs
	SpaceSaved int64    // bytes
	AvgRatio   *float64 // mean output/source size; nil with no completed jobs
	AvgVMAF    *float64 // mean VMAF of completed jobs that measured it
}

// Bucket sizes for grouping savings over time.
const (
	BucketDay  = "day"
	BucketWeek = "week" // starting Monday
)

// SavingsBucket is the space saved by the jobs completed in one day or week.
type SavingsBucket struct {
	Start string // YYYY-MM-DD of the bucket's first day, local time
	Saved int64  // bytes
	Jobs  int64
}

// Breakdown is the number and total size of present files sharing a format or state.
type Breakdown struct {
	Format   string
	Status   Status
	SkipKind SkipKind
	Count    int64
	Size     int64 // bytes
}

// TopSaving is one completed job and how much it saved.
type TopSaving struct {
	Name       string
	Path       string
	SourceSize int64 // bytes
	OutputSize int64 // bytes
	FinishedAt int64 // unix seconds
}

// Saved is the space the job saved.
func (t TopSaving) Saved() int64 { return t.SourceSize - t.OutputSize }
