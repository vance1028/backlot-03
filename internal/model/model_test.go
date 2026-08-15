package model_test

import (
	"reflect"
	"testing"

	"backlot/internal/model"
)

func TestBuildStatusHelpers(t *testing.T) {
	if len(model.KnownBuildStatuses()) != 4 {
		t.Fatalf("statuses = %d, want 4", len(model.KnownBuildStatuses()))
	}
	if !model.ValidBuildStatus(model.StatusInspected) || model.ValidBuildStatus(model.BuildStatus("painted")) {
		t.Fatal("build status validation is wrong")
	}
}

func TestAcceptedNeedsAnAcceptanceRecord(t *testing.T) {
	cases := []struct {
		name      string
		structure *model.SetStructure
		accepted  bool
		inspected bool
	}{
		{"nil structure", nil, false, false},
		{"never inspected", &model.SetStructure{ID: "ST-1"}, false, false},
		{
			"inspection failed",
			&model.SetStructure{ID: "ST-2", Acceptance: &model.Acceptance{Inspector: "张工", Passed: false}},
			false, true,
		},
		{
			"inspection passed",
			&model.SetStructure{ID: "ST-3", Acceptance: &model.Acceptance{Inspector: "张工", Passed: true}},
			true, true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.structure.Accepted(); got != tc.accepted {
				t.Errorf("Accepted() = %t, want %t", got, tc.accepted)
			}
			if got := tc.structure.Inspected(); got != tc.inspected {
				t.Errorf("Inspected() = %t, want %t", got, tc.inspected)
			}
		})
	}
}

func TestStructureCloneIsDeep(t *testing.T) {
	structure := &model.SetStructure{
		ID: "ST-1", Name: "主街商铺 A 排", AreaSqm: 6_400,
		Acceptance: &model.Acceptance{Inspector: "张工", Passed: true, Findings: []string{"复检"}},
	}
	clone := structure.Clone()
	clone.Acceptance.Passed = false
	clone.Acceptance.Findings[0] = "tampered"
	clone.Name = "改名"

	if !structure.Accepted() {
		t.Fatal("the acceptance record leaked through the clone")
	}
	if structure.Acceptance.Findings[0] != "复检" {
		t.Fatalf("findings leaked: %v", structure.Acceptance.Findings)
	}
	if structure.Name != "主街商铺 A 排" {
		t.Fatalf("name leaked: %q", structure.Name)
	}
	if (*model.SetStructure)(nil).Clone() != nil {
		t.Fatal("cloning nil must return nil")
	}
	if (*model.Acceptance)(nil).Clone() != nil {
		t.Fatal("cloning a nil acceptance must return nil")
	}
}

func TestBookingOverlapUsesHalfOpenWindows(t *testing.T) {
	base := model.Booking{StageID: "S-01", Date: "2026-03-10", StartHour: 10, EndHour: 12}
	cases := []struct {
		name  string
		other model.Booking
		want  bool
	}{
		{"identical", model.Booking{StageID: "S-01", Date: "2026-03-10", StartHour: 10, EndHour: 12}, true},
		{"contained", model.Booking{StageID: "S-01", Date: "2026-03-10", StartHour: 11, EndHour: 12}, true},
		{"straddles the start", model.Booking{StageID: "S-01", Date: "2026-03-10", StartHour: 9, EndHour: 11}, true},
		{"straddles the end", model.Booking{StageID: "S-01", Date: "2026-03-10", StartHour: 11, EndHour: 13}, true},
		{"back to back after", model.Booking{StageID: "S-01", Date: "2026-03-10", StartHour: 12, EndHour: 14}, false},
		{"back to back before", model.Booking{StageID: "S-01", Date: "2026-03-10", StartHour: 8, EndHour: 10}, false},
		{"another day", model.Booking{StageID: "S-01", Date: "2026-03-11", StartHour: 10, EndHour: 12}, false},
		{"another stage", model.Booking{StageID: "S-02", Date: "2026-03-10", StartHour: 10, EndHour: 12}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := base.Overlaps(tc.other); got != tc.want {
				t.Fatalf("Overlaps = %t, want %t", got, tc.want)
			}
			if got := tc.other.Overlaps(base); got != tc.want {
				t.Fatalf("Overlaps is not symmetric: %t, want %t", got, tc.want)
			}
		})
	}
}

func TestStageOpenHours(t *testing.T) {
	if got := (model.Stage{OpenHour: 8, ShutHour: 22}).OpenHours(); got != 14 {
		t.Fatalf("open hours = %d, want 14", got)
	}
	if got := (model.Stage{OpenHour: 22, ShutHour: 8}).OpenHours(); got != 0 {
		t.Fatalf("inverted open hours = %d, want 0", got)
	}
}

func TestShootDayHelpers(t *testing.T) {
	day := &model.ShootDay{
		ID: "SD-1",
		Scenes: []model.Scene{
			{Number: "12", Pages: 3},
			{Number: "13", Pages: 2},
		},
	}
	if got := day.TotalPages(); got != 5 {
		t.Fatalf("total pages = %d, want 5", got)
	}
	clone := day.Clone()
	clone.Scenes[0].Pages = 99
	if day.Scenes[0].Pages != 3 {
		t.Fatalf("scenes leaked: %+v", day.Scenes)
	}
	if (*model.ShootDay)(nil).Clone() != nil {
		t.Fatal("cloning nil must return nil")
	}
}

func TestSortEntriesByDatePutsPreviewsFirst(t *testing.T) {
	entries := []model.BoxOfficeEntry{
		{Date: "2026-08-01", Kind: model.ReleaseRegular, Gross: 2},
		{Date: "2026-07-31", Kind: model.ReleasePreview, Gross: 1},
		{Date: "2026-08-01", Kind: model.ReleasePreview, Gross: 3},
	}
	model.SortEntriesByDate(entries)
	want := []int64{1, 3, 2}
	got := make([]int64, 0, len(entries))
	for _, entry := range entries {
		got = append(got, entry.Gross)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestFormatYi(t *testing.T) {
	cases := []struct {
		amount int64
		want   string
	}{
		{0, "0.00亿"},
		{1 * model.Yi, "1.00亿"},
		{5 * model.Yi, "5.00亿"},
		{160_000_000, "1.60亿"},
		{345_000_000, "3.45亿"},
		{99_999_999, "0.99亿"},
		{12 * model.Yi, "12.00亿"},
	}
	for _, tc := range cases {
		if got := model.FormatYi(tc.amount); got != tc.want {
			t.Errorf("FormatYi(%d) = %q, want %q", tc.amount, got, tc.want)
		}
	}
}

func TestDateHelpers(t *testing.T) {
	parsed, err := model.ParseDate("2026-08-15")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if model.FormatDate(parsed) != "2026-08-15" {
		t.Fatalf("round trip = %q", model.FormatDate(parsed))
	}
	if _, err := model.ParseDate("2026/08/15"); err == nil {
		t.Fatal("malformed date: want error, got nil")
	}
}
