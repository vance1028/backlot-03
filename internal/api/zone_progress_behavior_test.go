package api_test

import (
	"net/http"
	"testing"
)

// TestZoneProgressCountsSetsThatWereNotInspectedYet checks the build progress of
// a zone that still has structures nobody inspected yet.
//
// The Middle East set is the interesting case: four structures passed
// acceptance, one failed it, two are still being built and one is only planned.
func TestZoneProgressCountsSetsThatWereNotInspectedYet(t *testing.T) {
	env := newEnv(t)

	progress := env.zoneProgress("Z-MIDEAST")

	if progress.PlannedStructures != 212 || progress.PlannedAreaSqm != 103_000 {
		t.Fatalf("plan = %d structures / %d sqm, want 212 / 103000",
			progress.PlannedStructures, progress.PlannedAreaSqm)
	}
	if progress.Structures != 8 {
		t.Fatalf("structures = %d, want 8", progress.Structures)
	}
	if progress.BuiltAreaSqm != 37_500 {
		t.Fatalf("built area = %d, want 37500", progress.BuiltAreaSqm)
	}
	if progress.InspectedStructures != 5 {
		t.Fatalf("inspected structures = %d, want 5", progress.InspectedStructures)
	}
	if progress.PendingStructures != 3 {
		t.Fatalf("pending structures = %d, want 3", progress.PendingStructures)
	}
	if progress.AcceptedStructures != 4 {
		t.Fatalf("accepted structures = %d, want 4", progress.AcceptedStructures)
	}
	if progress.AcceptedAreaSqm != 23_000 {
		t.Fatalf("accepted area = %d, want 23000", progress.AcceptedAreaSqm)
	}
	if progress.AcceptedAreaPercent != 22 {
		t.Fatalf("accepted area percent = %d, want 22", progress.AcceptedAreaPercent)
	}
	if progress.ByStatus["building"] != 2 || progress.ByStatus["planned"] != 1 || progress.ByStatus["inspected"] != 5 {
		t.Fatalf("by status = %v", progress.ByStatus)
	}
}

// TestZoneProgressOfEveryZone checks the progress of the remaining zones, which
// also contain structures that were never inspected.
func TestZoneProgressOfEveryZone(t *testing.T) {
	env := newEnv(t)

	cases := []struct {
		zoneID    string
		structs   int
		accepted  int
		pending   int
		acceptedM int
	}{
		{"Z-DESERT", 2, 1, 1, 2_200},
		{"Z-MIDEAST", 8, 4, 3, 23_000},
		{"Z-OLDPORT", 2, 1, 1, 2_600},
	}
	for _, tc := range cases {
		t.Run(tc.zoneID, func(t *testing.T) {
			env := env.with(t)
			progress := env.zoneProgress(tc.zoneID)
			if progress.Structures != tc.structs {
				t.Errorf("structures = %d, want %d", progress.Structures, tc.structs)
			}
			if progress.AcceptedStructures != tc.accepted {
				t.Errorf("accepted structures = %d, want %d", progress.AcceptedStructures, tc.accepted)
			}
			if progress.PendingStructures != tc.pending {
				t.Errorf("pending structures = %d, want %d", progress.PendingStructures, tc.pending)
			}
			if progress.AcceptedAreaSqm != tc.acceptedM {
				t.Errorf("accepted area = %d, want %d", progress.AcceptedAreaSqm, tc.acceptedM)
			}
		})
	}
}

// TestZoneProgressOfAZoneWithoutAnyInspection checks a zone in which nothing has
// been inspected at all.
func TestZoneProgressOfAZoneWithoutAnyInspection(t *testing.T) {
	env := newEnv(t)

	rec := env.do(http.MethodPost, "/api/zones/Z-DESERT/structures", map[string]any{
		"zone_id":  "Z-DESERT",
		"name":     "临时车队营地",
		"kind":     "camp",
		"area_sqm": 500,
		"floors":   1,
	})
	env.expectStatus(rec, http.StatusCreated, "add structure")

	progress := env.zoneProgress("Z-DESERT")
	if progress.Structures != 3 {
		t.Fatalf("structures = %d, want 3", progress.Structures)
	}
	if progress.PendingStructures != 2 {
		t.Fatalf("pending structures = %d, want 2", progress.PendingStructures)
	}
	if progress.AcceptedStructures != 1 || progress.AcceptedAreaSqm != 2_200 {
		t.Fatalf("accepted = %d structures / %d sqm, want 1 / 2200",
			progress.AcceptedStructures, progress.AcceptedAreaSqm)
	}
}

// TestOverviewSumsTheZoneProgress checks the film base wide numbers.
func TestOverviewSumsTheZoneProgress(t *testing.T) {
	env := newEnv(t)

	rec := env.do(http.MethodGet, "/api/report/overview", nil)
	env.expectStatus(rec, http.StatusOK, "overview")

	var overview struct {
		Zones               int `json:"zones"`
		Structures          int `json:"structures"`
		PlannedAreaSqm      int `json:"planned_area_sqm"`
		BuiltAreaSqm        int `json:"built_area_sqm"`
		AcceptedAreaSqm     int `json:"accepted_area_sqm"`
		AcceptedStructures  int `json:"accepted_structures"`
		PendingStructures   int `json:"pending_structures"`
		AcceptedAreaPercent int `json:"accepted_area_percent"`
	}
	env.decodeBody(rec, &overview)

	if overview.Zones != 3 || overview.Structures != 12 {
		t.Fatalf("overview = %+v, want 3 zones and 12 structures", overview)
	}
	if overview.PlannedAreaSqm != 145_000 {
		t.Fatalf("planned area = %d, want 145000", overview.PlannedAreaSqm)
	}
	if overview.BuiltAreaSqm != 44_600 {
		t.Fatalf("built area = %d, want 44600", overview.BuiltAreaSqm)
	}
	if overview.AcceptedAreaSqm != 27_800 {
		t.Fatalf("accepted area = %d, want 27800", overview.AcceptedAreaSqm)
	}
	if overview.AcceptedStructures != 6 || overview.PendingStructures != 5 {
		t.Fatalf("overview = %+v, want 6 accepted and 5 pending structures", overview)
	}
	if overview.AcceptedAreaPercent != 19 {
		t.Fatalf("accepted area percent = %d, want 19", overview.AcceptedAreaPercent)
	}
}

// TestZoneProgressOfAnUnknownZone covers the failure path.
func TestZoneProgressOfAnUnknownZone(t *testing.T) {
	env := newEnv(t)
	rec := env.do(http.MethodGet, "/api/zones/Z-NOPE/progress", nil)
	env.expectStatus(rec, http.StatusNotFound, "progress of an unknown zone")
}
