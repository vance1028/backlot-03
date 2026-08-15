// Package boxoffice aggregates the daily box office of a picture into the
// running totals and the milestones the marketing wall shows.
package boxoffice

import (
	"fmt"

	"backlot/internal/errs"
	"backlot/internal/model"
	"backlot/internal/store"
)

// Thresholds returns the milestones the marketing wall tracks, in yuan and in
// ascending order.
func Thresholds() []int64 {
	return []int64{1 * model.Yi, 3 * model.Yi, 5 * model.Yi}
}

// Milestone is one tracked box office threshold.
type Milestone struct {
	// Threshold is the tracked amount in yuan.
	Threshold int64 `json:"threshold"`
	// Label renders the threshold the way the wall shows it.
	Label string `json:"label"`
	// Reached reports whether the running total ever got to the threshold.
	Reached bool `json:"reached"`
	// ReachedOn is the first day on which the running total was at least the
	// threshold. It is empty while the milestone has not been reached.
	ReachedOn string `json:"reached_on,omitempty"`
	// CumulativeOn is the running total on ReachedOn.
	CumulativeOn int64 `json:"cumulative_on,omitempty"`
	// DayIndex is the one based index of ReachedOn inside the release run.
	DayIndex int `json:"day_index,omitempty"`
}

// RunningTotal is the cumulative box office after one day.
type RunningTotal struct {
	Date       string            `json:"date"`
	Kind       model.ReleaseKind `json:"kind"`
	Gross      int64             `json:"gross"`
	Cumulative int64             `json:"cumulative"`
	Admissions int               `json:"admissions"`
	DayIndex   int               `json:"day_index"`
}

// Summary is the aggregated box office of one picture.
type Summary struct {
	ProductionID string `json:"production_id"`
	Title        string `json:"title,omitempty"`
	// Days counts every reported day, previews included.
	Days int `json:"days"`
	// RegularDays counts the days of the regular run, previews excluded.
	RegularDays int `json:"regular_days"`
	// TotalGross is the cumulative box office in yuan, previews included.
	TotalGross int64  `json:"total_gross"`
	TotalLabel string `json:"total_label"`
	// PreviewGross is the part of the total that came from paid previews.
	PreviewGross    int64 `json:"preview_gross"`
	TotalAdmissions int   `json:"total_admissions"`
	// AverageRegularGross is the total divided by the days of the regular run.
	AverageRegularGross int64  `json:"average_regular_gross"`
	PeakDate            string `json:"peak_date,omitempty"`
	PeakGross           int64  `json:"peak_gross"`
	FirstDate           string `json:"first_date,omitempty"`
	LastDate            string `json:"last_date,omitempty"`

	RunningTotals []RunningTotal `json:"running_totals"`
	Milestones    []Milestone    `json:"milestones"`
}

// Milestone returns the tracked milestone for a threshold.
func (s Summary) Milestone(threshold int64) (Milestone, bool) {
	for _, milestone := range s.Milestones {
		if milestone.Threshold == threshold {
			return milestone, true
		}
	}
	return Milestone{}, false
}

// ReachedMilestones returns only the milestones that have been reached.
func (s Summary) ReachedMilestones() []Milestone {
	out := make([]Milestone, 0, len(s.Milestones))
	for _, milestone := range s.Milestones {
		if milestone.Reached {
			out = append(out, milestone)
		}
	}
	return out
}

// LatestMilestone returns the highest milestone that has been reached.
func (s Summary) LatestMilestone() (Milestone, bool) {
	reached := s.ReachedMilestones()
	if len(reached) == 0 {
		return Milestone{}, false
	}
	return reached[len(reached)-1], true
}

// Service aggregates the stored box office reports.
type Service struct {
	store *store.Store
}

// New builds a box office service.
func New(st *store.Store) *Service {
	return &Service{store: st}
}

// Summarize aggregates the box office of one picture.
func (s *Service) Summarize(productionID string) (Summary, error) {
	if productionID == "" {
		return Summary{}, fmt.Errorf("summarize box office: production_id is required: %w", errs.ErrInvalid)
	}
	production, err := s.store.Production(productionID)
	if err != nil {
		return Summary{}, fmt.Errorf("summarize box office: production %s: %w", productionID, err)
	}
	entries := s.store.ListBoxOffice(productionID)
	summary := Summarize(entries)
	summary.ProductionID = productionID
	summary.Title = production.Title
	return summary, nil
}

// Summarize aggregates a set of box office days.
//
// The entries are expected in calendar order; Summarize sorts them anyway so a
// caller cannot change the result by handing them over in a different order.
func Summarize(entries []model.BoxOfficeEntry) Summary {
	ordered := make([]model.BoxOfficeEntry, len(entries))
	copy(ordered, entries)
	model.SortEntriesByDate(ordered)

	summary := Summary{
		RunningTotals: make([]RunningTotal, 0, len(ordered)),
		Milestones:    make([]Milestone, 0, len(Thresholds())),
	}

	cumulative := int64(0)
	for index, entry := range ordered {
		cumulative += entry.Gross
		summary.Days++
		if entry.Kind == model.ReleasePreview {
			summary.PreviewGross += entry.Gross
		} else {
			summary.RegularDays++
		}
		summary.TotalAdmissions += entry.Admissions
		if entry.Gross > summary.PeakGross {
			summary.PeakGross = entry.Gross
			summary.PeakDate = entry.Date
		}
		if summary.FirstDate == "" {
			summary.FirstDate = entry.Date
		}
		summary.LastDate = entry.Date

		summary.RunningTotals = append(summary.RunningTotals, RunningTotal{
			Date:       entry.Date,
			Kind:       entry.Kind,
			Gross:      entry.Gross,
			Cumulative: cumulative,
			Admissions: entry.Admissions,
			DayIndex:   index + 1,
		})
	}
	summary.TotalGross = cumulative
	summary.TotalLabel = model.FormatYi(cumulative)
	if summary.RegularDays > 0 {
		summary.AverageRegularGross = cumulative / int64(summary.RegularDays)
	}

	for _, threshold := range Thresholds() {
		summary.Milestones = append(summary.Milestones, milestoneFor(threshold, summary.RunningTotals))
	}
	return summary
}

// milestoneFor finds the first day whose running total reaches the threshold.
//
// A day that lands exactly on the threshold already counts as reached, which is
// how the box office wall announces a milestone.
func milestoneFor(threshold int64, totals []RunningTotal) Milestone {
	milestone := Milestone{
		Threshold: threshold,
		Label:     model.FormatYi(threshold),
	}
	for _, total := range totals {
		if total.Cumulative >= threshold {
			milestone.Reached = true
			milestone.ReachedOn = total.Date
			milestone.CumulativeOn = total.Cumulative
			milestone.DayIndex = total.DayIndex
			return milestone
		}
	}
	return milestone
}
