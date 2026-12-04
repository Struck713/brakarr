package controllers

import (
	"context"
	"net/http"
	"time"

	"github.com/Struck713/brakarr/internal/media"
	"github.com/Struck713/brakarr/internal/web/templates"
	"github.com/labstack/echo/v5"
)

// StatsStore is the persistence the statistics page reads from.
type StatsStore interface {
	StatsSummary(ctx context.Context) (media.StatsSummary, error)
	Snapshots(ctx context.Context, since int64) ([]media.Snapshot, error)
	SavingsByBucket(ctx context.Context, since int64, bucket string) ([]media.SavingsBucket, error)
	FormatBreakdown(ctx context.Context) ([]media.Breakdown, error)
	StatusBreakdown(ctx context.Context) ([]media.Breakdown, error)
	TopSavings(ctx context.Context, limit int) ([]media.TopSaving, error)
}

// topSavingsLimit is how many of the biggest savings the page lists.
const topSavingsLimit = 10

// StatsController serves the statistics page.
type StatsController struct {
	db  StatsStore
	now func() time.Time
}

// NewStatsController creates a StatsController backed by the store.
func NewStatsController(db StatsStore) *StatsController {
	return &StatsController{db: db, now: time.Now}
}

// Register adds the statistics routes to the router.
func (s *StatsController) Register(e *echo.Echo) {
	e.GET("/stats", s.Index)
	e.GET("/stats/charts", s.Charts)
}

// Index renders the full statistics page.
func (s *StatsController) Index(c *echo.Context) error {
	ctx := c.Request().Context()

	summary, err := s.db.StatsSummary(ctx)
	if err != nil {
		return err
	}
	view := templates.StatsView{Summary: summary}
	if view.Charts, err = s.charts(ctx, summary, c.QueryParam("range")); err != nil {
		return err
	}
	if view.Formats, err = s.db.FormatBreakdown(ctx); err != nil {
		return err
	}
	if view.Statuses, err = s.db.StatusBreakdown(ctx); err != nil {
		return err
	}
	if view.Top, err = s.db.TopSavings(ctx, topSavingsLimit); err != nil {
		return err
	}
	return Render(c, http.StatusOK, templates.StatsPage(view))
}

// Charts renders the charts for the requested time range as a partial.
func (s *StatsController) Charts(c *echo.Context) error {
	ctx := c.Request().Context()

	summary, err := s.db.StatsSummary(ctx)
	if err != nil {
		return err
	}
	charts, err := s.charts(ctx, summary, c.QueryParam("range"))
	if err != nil {
		return err
	}
	return Render(c, http.StatusOK, templates.StatsCharts(charts))
}

// statsRange is a selectable time range: how many days it covers (0 for all time) and how
// savings are bucketed.
type statsRange struct {
	days   int
	bucket string
}

var statsRanges = map[string]statsRange{
	templates.Range30d: {30, media.BucketDay},
	templates.Range90d: {90, media.BucketDay},
	templates.Range1y:  {365, media.BucketWeek},
	templates.RangeAll: {0, media.BucketWeek},
}

// charts loads the chart data for the named range, falling back to the default range. The
// library series ends with today's live totals, so it is current between crawls.
func (s *StatsController) charts(ctx context.Context, summary media.StatsSummary, name string) (templates.ChartsView, error) {
	r, ok := statsRanges[name]
	if !ok {
		name, r = templates.RangeDefault, statsRanges[templates.RangeDefault]
	}

	now := s.now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var since int64
	if r.days > 0 {
		since = today.AddDate(0, 0, 1-r.days).Unix()
	}

	snapshots, err := s.db.Snapshots(ctx, since)
	if err != nil {
		return templates.ChartsView{}, err
	}
	live := media.Snapshot{
		Day:          today.Format(time.DateOnly),
		TakenAt:      now.Unix(),
		FileCount:    summary.FileCount,
		TotalSize:    summary.TotalSize,
		OriginalSize: summary.OriginalSize,
		HEVCCount:    summary.HEVCCount,
	}
	if n := len(snapshots); n > 0 && snapshots[n-1].Day == live.Day {
		snapshots = snapshots[:n-1]
	}
	if live.FileCount > 0 || len(snapshots) > 0 {
		snapshots = append(snapshots, live)
	}

	savings, err := s.db.SavingsByBucket(ctx, since, r.bucket)
	if err != nil {
		return templates.ChartsView{}, err
	}
	return templates.ChartsView{
		Range:     name,
		Bucket:    r.bucket,
		Since:     time.Unix(since, 0).In(now.Location()),
		Today:     today,
		Snapshots: snapshots,
		Savings:   savings,
	}, nil
}
