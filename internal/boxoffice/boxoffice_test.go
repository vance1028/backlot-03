package boxoffice_test

import (
	"errors"
	"testing"

	"backlot/internal/boxoffice"
	"backlot/internal/errs"
	"backlot/internal/model"
	"backlot/internal/seed"
	"backlot/internal/store"
)

func TestThresholdsAreAscending(t *testing.T) {
	thresholds := boxoffice.Thresholds()
	if len(thresholds) != 3 {
		t.Fatalf("thresholds = %v, want 3", thresholds)
	}
	previous := int64(0)
	for _, threshold := range thresholds {
		if threshold <= previous {
			t.Fatalf("thresholds are not ascending: %v", thresholds)
		}
		previous = threshold
	}
}

func TestSummarizeCountsPreviewsSeparately(t *testing.T) {
	summary := boxoffice.Summarize([]model.BoxOfficeEntry{
		{Date: "2026-07-31", Kind: model.ReleasePreview, Gross: 12_000_000, Admissions: 280_000},
		day("2026-08-01", 48_000_000),
		day("2026-08-02", 40_000_000),
	})

	if summary.Days != 3 {
		t.Errorf("days = %d, want 3", summary.Days)
	}
	if summary.RegularDays != 2 {
		t.Errorf("regular days = %d, want 2", summary.RegularDays)
	}
	if summary.PreviewGross != 12_000_000 {
		t.Errorf("preview gross = %d, want 12000000", summary.PreviewGross)
	}
	if summary.TotalGross != 100_000_000 {
		t.Errorf("total gross = %d, want 100000000", summary.TotalGross)
	}
	if summary.AverageRegularGross != 50_000_000 {
		t.Errorf("average regular gross = %d, want 50000000", summary.AverageRegularGross)
	}
	if summary.FirstDate != "2026-07-31" || summary.LastDate != "2026-08-02" {
		t.Errorf("run = %s .. %s, want 2026-07-31 .. 2026-08-02", summary.FirstDate, summary.LastDate)
	}
}

func TestSummarizeFindsThePeakDay(t *testing.T) {
	summary := boxoffice.Summarize([]model.BoxOfficeEntry{
		day("2026-08-01", 48_000_000),
		day("2026-08-02", 100_000_000),
		day("2026-08-03", 60_000_000),
	})
	if summary.PeakDate != "2026-08-02" || summary.PeakGross != 100_000_000 {
		t.Fatalf("peak = %s / %d, want 2026-08-02 / 100000000", summary.PeakDate, summary.PeakGross)
	}
}

func TestSummarizeIsIndependentOfTheInputOrder(t *testing.T) {
	ordered := []model.BoxOfficeEntry{
		day("2026-08-01", 48_000_000),
		day("2026-08-02", 100_000_000),
		day("2026-08-03", 60_000_000),
	}
	shuffled := []model.BoxOfficeEntry{ordered[2], ordered[0], ordered[1]}

	first := boxoffice.Summarize(ordered)
	second := boxoffice.Summarize(shuffled)

	if first.TotalGross != second.TotalGross {
		t.Fatalf("totals differ: %d and %d", first.TotalGross, second.TotalGross)
	}
	for i := range first.RunningTotals {
		if first.RunningTotals[i] != second.RunningTotals[i] {
			t.Fatalf("running totals differ at %d: %+v and %+v",
				i, first.RunningTotals[i], second.RunningTotals[i])
		}
	}
	// Summarize must not reorder the slice the caller handed over.
	if shuffled[0].Date != "2026-08-03" {
		t.Fatalf("the input slice was reordered: %+v", shuffled)
	}
}

func TestSummarizeOfAnEmptyRun(t *testing.T) {
	summary := boxoffice.Summarize(nil)
	if summary.Days != 0 || summary.TotalGross != 0 {
		t.Fatalf("summary = %+v, want an empty run", summary)
	}
	if summary.AverageRegularGross != 0 {
		t.Fatalf("average = %d, want 0", summary.AverageRegularGross)
	}
	if len(summary.Milestones) != 3 {
		t.Fatalf("milestones = %d, want 3 tracked thresholds", len(summary.Milestones))
	}
	for _, milestone := range summary.Milestones {
		if milestone.Reached {
			t.Fatalf("milestone %s is reached on an empty run", milestone.Label)
		}
	}
	if _, ok := summary.LatestMilestone(); ok {
		t.Fatal("an empty run must not report a latest milestone")
	}
}

func TestSummarizeRequiresAKnownProduction(t *testing.T) {
	st := store.New()
	if err := seed.Load(st); err != nil {
		t.Fatalf("load reference data: %v", err)
	}
	svc := boxoffice.New(st)

	if _, err := svc.Summarize(""); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("empty production: err = %v, want invalid", err)
	}
	if _, err := svc.Summarize("P-NOPE"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("unknown production: err = %v, want not found", err)
	}
	summary, err := svc.Summarize("P-HARBOR")
	if err != nil {
		t.Fatalf("summarize a production without reports: %v", err)
	}
	if summary.Days != 0 || summary.Title != "港湾来信" {
		t.Fatalf("summary = %+v, want an empty run for 港湾来信", summary)
	}
}

func TestMilestoneLookupOfAnUntrackedThreshold(t *testing.T) {
	summary := boxoffice.Summarize([]model.BoxOfficeEntry{day("2026-08-01", 1*model.Yi)})
	if _, ok := summary.Milestone(2 * model.Yi); ok {
		t.Fatal("two hundred million is not a tracked threshold")
	}
}
