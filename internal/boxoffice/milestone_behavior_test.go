package boxoffice_test

import (
	"testing"

	"backlot/internal/boxoffice"
	"backlot/internal/model"
	"backlot/internal/seed"
	"backlot/internal/store"
)

// day builds one regular box office day.
func day(date string, gross int64) model.BoxOfficeEntry {
	return model.BoxOfficeEntry{
		ProductionID: "P-TEST",
		Date:         date,
		Kind:         model.ReleaseRegular,
		Gross:        gross,
		Admissions:   int(gross / 40),
	}
}

// TestMilestoneIsReachedOnTheDayTheTotalGetsThere checks the milestone tracking:
// a day whose running total lands exactly on a threshold already counts, which is
// how the box office wall announces a milestone.
func TestMilestoneIsReachedOnTheDayTheTotalGetsThere(t *testing.T) {
	// The run crosses one hundred million on day three, lands exactly on three
	// hundred million on day six and exactly on five hundred million on day nine.
	entries := []model.BoxOfficeEntry{
		{ProductionID: "P-TEST", Date: "2026-07-31", Kind: model.ReleasePreview, Gross: 12_000_000},
		day("2026-08-01", 48_000_000),
		day("2026-08-02", 100_000_000),
		day("2026-08-03", 60_000_000),
		day("2026-08-04", 50_000_000),
		day("2026-08-05", 30_000_000),
		day("2026-08-06", 45_000_000),
		day("2026-08-07", 75_000_000),
		day("2026-08-08", 80_000_000),
	}

	summary := boxoffice.Summarize(entries)

	if summary.TotalGross != 5*model.Yi {
		t.Fatalf("total gross = %d, want %d", summary.TotalGross, 5*model.Yi)
	}
	if summary.TotalLabel != "5.00亿" {
		t.Fatalf("total label = %q, want 5.00亿", summary.TotalLabel)
	}

	want := []struct {
		threshold    int64
		reached      bool
		reachedOn    string
		cumulativeOn int64
		dayIndex     int
	}{
		{1 * model.Yi, true, "2026-08-02", 160_000_000, 3},
		{3 * model.Yi, true, "2026-08-05", 300_000_000, 6},
		{5 * model.Yi, true, "2026-08-08", 500_000_000, 9},
	}
	if len(summary.Milestones) != len(want) {
		t.Fatalf("milestones = %d, want %d", len(summary.Milestones), len(want))
	}
	for _, expected := range want {
		milestone, ok := summary.Milestone(expected.threshold)
		if !ok {
			t.Fatalf("milestone %d is missing", expected.threshold)
		}
		if milestone.Reached != expected.reached {
			t.Errorf("milestone %s reached = %t, want %t", milestone.Label, milestone.Reached, expected.reached)
		}
		if milestone.ReachedOn != expected.reachedOn {
			t.Errorf("milestone %s reached on %q, want %q", milestone.Label, milestone.ReachedOn, expected.reachedOn)
		}
		if milestone.CumulativeOn != expected.cumulativeOn {
			t.Errorf("milestone %s cumulative = %d, want %d", milestone.Label, milestone.CumulativeOn, expected.cumulativeOn)
		}
		if milestone.DayIndex != expected.dayIndex {
			t.Errorf("milestone %s day index = %d, want %d", milestone.Label, milestone.DayIndex, expected.dayIndex)
		}
	}

	latest, ok := summary.LatestMilestone()
	if !ok {
		t.Fatal("no milestone was reached, want the five hundred million one")
	}
	if latest.Threshold != 5*model.Yi || latest.ReachedOn != "2026-08-08" {
		t.Fatalf("latest milestone = %+v, want the five hundred million one on 2026-08-08", latest)
	}
	if got := len(summary.ReachedMilestones()); got != 3 {
		t.Fatalf("reached milestones = %d, want 3", got)
	}
}

// TestMilestoneOnTheExactThresholdCountsImmediately isolates the day a running
// total lands exactly on a threshold.
func TestMilestoneOnTheExactThresholdCountsImmediately(t *testing.T) {
	cases := []struct {
		name      string
		entries   []model.BoxOfficeEntry
		threshold int64
		reached   bool
		reachedOn string
	}{
		{
			name:      "single day lands exactly on the threshold",
			entries:   []model.BoxOfficeEntry{day("2026-08-01", 1*model.Yi)},
			threshold: 1 * model.Yi,
			reached:   true,
			reachedOn: "2026-08-01",
		},
		{
			name:      "single day crosses the threshold",
			entries:   []model.BoxOfficeEntry{day("2026-08-01", 1*model.Yi+1)},
			threshold: 1 * model.Yi,
			reached:   true,
			reachedOn: "2026-08-01",
		},
		{
			name:      "single day stays one yuan below",
			entries:   []model.BoxOfficeEntry{day("2026-08-01", 1*model.Yi-1)},
			threshold: 1 * model.Yi,
			reached:   false,
			reachedOn: "",
		},
		{
			name: "the second day lands exactly on the threshold",
			entries: []model.BoxOfficeEntry{
				day("2026-08-01", 60_000_000),
				day("2026-08-02", 40_000_000),
			},
			threshold: 1 * model.Yi,
			reached:   true,
			reachedOn: "2026-08-02",
		},
		{
			name: "the last day of the run lands exactly on the threshold",
			entries: []model.BoxOfficeEntry{
				day("2026-08-01", 2*model.Yi),
				day("2026-08-02", 2*model.Yi),
				day("2026-08-03", 1*model.Yi),
			},
			threshold: 5 * model.Yi,
			reached:   true,
			reachedOn: "2026-08-03",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			summary := boxoffice.Summarize(tc.entries)
			milestone, ok := summary.Milestone(tc.threshold)
			if !ok {
				t.Fatalf("milestone %d is not tracked", tc.threshold)
			}
			if milestone.Reached != tc.reached {
				t.Fatalf("reached = %t, want %t", milestone.Reached, tc.reached)
			}
			if milestone.ReachedOn != tc.reachedOn {
				t.Fatalf("reached on = %q, want %q", milestone.ReachedOn, tc.reachedOn)
			}
		})
	}
}

// TestMilestonesOfTheSeededRun checks the milestones of the demo picture.
func TestMilestonesOfTheSeededRun(t *testing.T) {
	st := store.New()
	if err := seed.Load(st); err != nil {
		t.Fatalf("load reference data: %v", err)
	}
	summary, err := boxoffice.New(st).Summarize(seed.ProductionID)
	if err != nil {
		t.Fatalf("summarize: %v", err)
	}

	if summary.TotalGross != 5*model.Yi {
		t.Fatalf("total gross = %d, want exactly five hundred million", summary.TotalGross)
	}
	reached := summary.ReachedMilestones()
	if len(reached) != 3 {
		t.Fatalf("reached milestones = %d, want 3", len(reached))
	}
	five, ok := summary.Milestone(5 * model.Yi)
	if !ok {
		t.Fatal("the five hundred million milestone is not tracked")
	}
	if !five.Reached {
		t.Fatal("the run totals five hundred million, so that milestone has to be reached")
	}
	if five.ReachedOn != "2026-08-08" {
		t.Fatalf("five hundred million reached on %q, want 2026-08-08", five.ReachedOn)
	}
	three, _ := summary.Milestone(3 * model.Yi)
	if three.ReachedOn != "2026-08-05" {
		t.Fatalf("three hundred million reached on %q, want 2026-08-05", three.ReachedOn)
	}
}
