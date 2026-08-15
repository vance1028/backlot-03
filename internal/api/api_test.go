package api_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHealthEndpointReportsOK(t *testing.T) {
	env := newEnv(t)
	rec := env.do(http.MethodGet, "/healthz", nil)
	env.expectStatus(rec, http.StatusOK, "healthz")

	var body struct {
		Status string `json:"status"`
		Time   string `json:"time"`
	}
	env.decodeBody(rec, &body)
	if body.Status != "ok" || body.Time == "" {
		t.Fatalf("health body = %+v", body)
	}
}

func TestReferenceListings(t *testing.T) {
	env := newEnv(t)

	type listing struct {
		Count int `json:"count"`
	}
	cases := []struct {
		path string
		want int
	}{
		{"/api/productions", 2},
		{"/api/zones", 3},
		{"/api/stages", 3},
		{"/api/shootdays", 2},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			env := env.with(t)
			rec := env.do(http.MethodGet, tc.path, nil)
			env.expectStatus(rec, http.StatusOK, tc.path)
			var body listing
			env.decodeBody(rec, &body)
			if body.Count != tc.want {
				t.Fatalf("count = %d, want %d", body.Count, tc.want)
			}
		})
	}
}

func TestStructureEndpoints(t *testing.T) {
	env := newEnv(t)

	rec := env.do(http.MethodGet, "/api/zones/Z-MIDEAST/structures", nil)
	env.expectStatus(rec, http.StatusOK, "structures")
	var listed struct {
		Count int             `json:"count"`
		Items []structureBody `json:"items"`
	}
	env.decodeBody(rec, &listed)
	if listed.Count != 8 {
		t.Fatalf("structures = %d, want 8", listed.Count)
	}

	rec = env.do(http.MethodGet, "/api/zones/Z-NOPE/structures", nil)
	env.expectStatus(rec, http.StatusNotFound, "structures of an unknown zone")

	rec = env.do(http.MethodGet, "/api/zones/Z-MIDEAST/ready", nil)
	env.expectStatus(rec, http.StatusOK, "ready structures")
	env.decodeBody(rec, &listed)
	if listed.Count != 4 {
		t.Fatalf("ready structures = %d, want 4", listed.Count)
	}

	rec = env.do(http.MethodPost, "/api/zones/Z-MIDEAST/structures", map[string]any{
		"zone_id": "Z-MIDEAST", "name": "新增货栈", "kind": "warehouse", "area_sqm": 1_000, "floors": 1,
	})
	env.expectStatus(rec, http.StatusCreated, "add structure")
	var created structureBody
	env.decodeBody(rec, &created)
	if created.Status != "planned" {
		t.Fatalf("status = %q, want planned", created.Status)
	}

	rec = env.do(http.MethodPost, "/api/structures/"+created.ID+"/advance", map[string]any{"status": "building"})
	env.expectStatus(rec, http.StatusOK, "advance")

	rec = env.do(http.MethodPost, "/api/structures/"+created.ID+"/inspect", map[string]any{
		"inspector": "张工", "passed": true,
	})
	env.expectStatus(rec, http.StatusOK, "inspect")

	rec = env.do(http.MethodGet, "/api/structures/"+created.ID, nil)
	env.expectStatus(rec, http.StatusOK, "get structure")

	rec = env.do(http.MethodGet, "/api/structures/ST-99999", nil)
	env.expectStatus(rec, http.StatusNotFound, "unknown structure")

	rec = env.do(http.MethodPost, "/api/structures/"+created.ID+"/advance", map[string]any{"status": "planned"})
	env.expectStatus(rec, http.StatusConflict, "illegal transition")

	rec = env.do(http.MethodPost, "/api/zones/Z-MIDEAST/structures", map[string]any{
		"zone_id": "Z-MIDEAST", "name": "", "area_sqm": 100,
	})
	env.expectStatus(rec, http.StatusBadRequest, "structure without a name")
}

func TestBookingEndpoints(t *testing.T) {
	env := newEnv(t)

	rec := env.do(http.MethodPost, "/api/bookings", map[string]any{
		"stage_id": "S-01", "production_id": "P-DRAGON", "date": "2026-03-10",
		"start_hour": 9, "end_hour": 12, "crew": "A 组",
	})
	env.expectStatus(rec, http.StatusCreated, "book")
	var booking struct {
		ID string `json:"id"`
	}
	env.decodeBody(rec, &booking)

	rec = env.do(http.MethodPost, "/api/bookings", map[string]any{
		"stage_id": "S-01", "production_id": "P-HARBOR", "date": "2026-03-10",
		"start_hour": 10, "end_hour": 13,
	})
	env.expectStatus(rec, http.StatusConflict, "colliding booking")

	rec = env.do(http.MethodPost, "/api/bookings", map[string]any{
		"stage_id": "S-01", "production_id": "P-HARBOR", "date": "2026-03-10",
		"start_hour": 5, "end_hour": 7,
	})
	env.expectStatus(rec, http.StatusBadRequest, "outside the stage hours")

	rec = env.do(http.MethodPost, "/api/bookings", map[string]any{
		"stage_id": "S-99", "production_id": "P-DRAGON", "date": "2026-03-10",
		"start_hour": 9, "end_hour": 12,
	})
	env.expectStatus(rec, http.StatusNotFound, "unknown stage")

	rec = env.do(http.MethodGet, "/api/stages/S-01/bookings", nil)
	env.expectStatus(rec, http.StatusOK, "bookings")
	var listed struct {
		Count int `json:"count"`
	}
	env.decodeBody(rec, &listed)
	if listed.Count != 1 {
		t.Fatalf("bookings = %d, want 1", listed.Count)
	}

	rec = env.do(http.MethodDelete, "/api/bookings/"+booking.ID, nil)
	env.expectStatus(rec, http.StatusOK, "cancel")
	rec = env.do(http.MethodDelete, "/api/bookings/"+booking.ID, nil)
	env.expectStatus(rec, http.StatusNotFound, "cancel twice")
}

func TestBoxOfficeEndpoints(t *testing.T) {
	env := newEnv(t)

	rec := env.do(http.MethodGet, "/api/boxoffice/P-DRAGON", nil)
	env.expectStatus(rec, http.StatusOK, "box office")
	var summary struct {
		TotalGross  int64  `json:"total_gross"`
		TotalLabel  string `json:"total_label"`
		Days        int    `json:"days"`
		RegularDays int    `json:"regular_days"`
		Milestones  []struct {
			Label     string `json:"label"`
			Reached   bool   `json:"reached"`
			ReachedOn string `json:"reached_on"`
		} `json:"milestones"`
	}
	env.decodeBody(rec, &summary)
	if summary.TotalGross != 500_000_000 || summary.TotalLabel != "5.00亿" {
		t.Fatalf("summary = %+v", summary)
	}
	if summary.Days != 9 || summary.RegularDays != 8 {
		t.Fatalf("summary = %+v, want 9 days of which 8 regular", summary)
	}
	if len(summary.Milestones) != 3 {
		t.Fatalf("milestones = %d, want 3", len(summary.Milestones))
	}

	rec = env.do(http.MethodGet, "/api/boxoffice/P-NOPE", nil)
	env.expectStatus(rec, http.StatusNotFound, "unknown picture")

	rec = env.do(http.MethodGet, "/api/boxoffice/P-DRAGON/wall", nil)
	env.expectStatus(rec, http.StatusOK, "wall")
	var wall struct {
		Headline string `json:"headline"`
	}
	env.decodeBody(rec, &wall)
	if !strings.Contains(wall.Headline, "亿") {
		t.Fatalf("headline = %q", wall.Headline)
	}
}

func TestShootDayEndpoints(t *testing.T) {
	env := newEnv(t)

	rec := env.do(http.MethodGet, "/api/shootdays/SD-0001", nil)
	env.expectStatus(rec, http.StatusOK, "shoot day")

	rec = env.do(http.MethodGet, "/api/shootdays/SD-9999", nil)
	env.expectStatus(rec, http.StatusNotFound, "unknown shoot day")

	rec = env.do(http.MethodGet, "/api/shootdays/SD-0001/readiness", nil)
	env.expectStatus(rec, http.StatusOK, "readiness")
	var readiness struct {
		Ready    bool     `json:"ready"`
		Blockers []string `json:"blockers"`
	}
	env.decodeBody(rec, &readiness)
	if !readiness.Ready || len(readiness.Blockers) != 0 {
		t.Fatalf("SD-0001 readiness = %+v, want ready", readiness)
	}

	rec = env.do(http.MethodGet, "/api/shootdays/SD-0002/readiness", nil)
	env.expectStatus(rec, http.StatusOK, "readiness")
	env.decodeBody(rec, &readiness)
	if readiness.Ready || len(readiness.Blockers) != 1 {
		t.Fatalf("SD-0002 readiness = %+v, want one blocker", readiness)
	}
}

func TestExportEndpoints(t *testing.T) {
	env := newEnv(t)
	dir := t.TempDir()

	path := filepath.Join(dir, "structures.csv")
	rec := env.do(http.MethodPost, "/api/exports/structures", map[string]any{
		"target": "Z-MIDEAST", "format": "csv", "path": path,
	})
	env.expectStatus(rec, http.StatusOK, "export structures")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the artefact was not written: %v", err)
	}

	rec = env.do(http.MethodPost, "/api/exports/structures", map[string]any{
		"target": "Z-MIDEAST", "format": "pdf", "path": path,
	})
	env.expectStatus(rec, http.StatusBadRequest, "unknown format")

	rec = env.do(http.MethodPost, "/api/exports/structures", map[string]any{"format": "csv", "path": path})
	env.expectStatus(rec, http.StatusBadRequest, "missing target")

	totals := filepath.Join(dir, "totals.csv")
	rec = env.do(http.MethodPost, "/api/exports/running-totals", map[string]any{
		"target": "P-DRAGON", "path": totals,
	})
	env.expectStatus(rec, http.StatusOK, "export running totals")

	sheet := filepath.Join(dir, "SD-0001.csv")
	rec = env.do(http.MethodPost, "/api/exports/callsheet", map[string]any{
		"target": "SD-0001", "path": sheet,
	})
	env.expectStatus(rec, http.StatusOK, "export call sheet")
}

func TestPipelineEndpoint(t *testing.T) {
	env := newEnv(t)

	rec := env.do(http.MethodPost, "/api/pipeline/run", map[string]any{
		"kind": "progress", "targets": []string{"Z-MIDEAST", "Z-DESERT"},
	})
	env.expectStatus(rec, http.StatusOK, "run pipeline")
	var body struct {
		Summary struct {
			Total     int `json:"total"`
			Succeeded int `json:"succeeded"`
		} `json:"summary"`
	}
	env.decodeBody(rec, &body)
	if body.Summary.Total != 2 || body.Summary.Succeeded != 2 {
		t.Fatalf("summary = %+v, want two succeeded jobs", body.Summary)
	}

	rec = env.do(http.MethodPost, "/api/pipeline/run", map[string]any{"targets": []string{"Z-MIDEAST"}})
	env.expectStatus(rec, http.StatusBadRequest, "pipeline without a kind")
}

func TestRejectedPayloads(t *testing.T) {
	env := newEnv(t)

	rec := env.do(http.MethodPost, "/api/bookings", map[string]any{"unknown_field": 1})
	env.expectStatus(rec, http.StatusBadRequest, "unknown field")

	rec = env.do(http.MethodPost, "/api/structures/ST-00001/inspect", map[string]any{
		"inspector": "张工", "passed": false,
	})
	env.expectStatus(rec, http.StatusBadRequest, "failed inspection without findings")
}
