package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"backlot/internal/api"
	"backlot/internal/boxoffice"
	"backlot/internal/construction"
	"backlot/internal/pipeline"
	"backlot/internal/report"
	"backlot/internal/schedule"
	"backlot/internal/seed"
	"backlot/internal/store"
)

// baseTime is a fixed clock so acceptance dates are deterministic.
var baseTime = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

// env is a fully wired backlot instance backed by the demo data set.
type env struct {
	t            *testing.T
	store        *store.Store
	construction *construction.Service
	schedule     *schedule.Service
	boxOffice    *boxoffice.Service
	report       *report.Service
	server       *api.Server
}

func newEnv(t *testing.T) *env {
	t.Helper()
	clock := func() time.Time { return baseTime }
	st := store.New()
	if err := seed.Load(st); err != nil {
		t.Fatalf("load reference data: %v", err)
	}
	con := construction.New(st, clock)
	structures, err := seed.Structures(con)
	if err != nil {
		t.Fatalf("load structures: %v", err)
	}
	if err := seed.ShootDays(st, structures); err != nil {
		t.Fatalf("load shoot days: %v", err)
	}
	sch := schedule.New(st, clock)
	box := boxoffice.New(st)
	rep := report.New(st, con, sch, box)
	runner := pipeline.New(pipeline.HandlerFunc(func(_ context.Context, job pipeline.Job) error {
		_, err := con.Progress(job.Target)
		return err
	}), pipeline.Config{Workers: 1, MaxAttempts: 1})

	return &env{
		t:            t,
		store:        st,
		construction: con,
		schedule:     sch,
		boxOffice:    box,
		report:       rep,
		server: api.NewServer(api.Deps{
			Store:        st,
			Construction: con,
			Schedule:     sch,
			BoxOffice:    box,
			Report:       rep,
			Pipeline:     runner,
			Now:          clock,
		}),
	}
}

// with rebinds the instance to a subtest so failures are reported there.
func (e *env) with(t *testing.T) *env {
	bound := *e
	bound.t = t
	return &bound
}

// do performs an HTTP request against the server.
func (e *env) do(method, path string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.server.ServeHTTP(rec, req)
	return rec
}

func (e *env) decodeBody(rec *httptest.ResponseRecorder, target any) {
	e.t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), target); err != nil {
		e.t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
}

func (e *env) expectStatus(rec *httptest.ResponseRecorder, want int, what string) {
	e.t.Helper()
	if rec.Code != want {
		e.t.Fatalf("%s: status = %d, want %d; body = %s", what, rec.Code, want, rec.Body.String())
	}
}

// progressBody is the decoded shape of a zone progress response.
type progressBody struct {
	ZoneID              string         `json:"zone_id"`
	Name                string         `json:"name"`
	PlannedStructures   int            `json:"planned_structures"`
	PlannedAreaSqm      int            `json:"planned_area_sqm"`
	Structures          int            `json:"structures"`
	BuiltAreaSqm        int            `json:"built_area_sqm"`
	InspectedStructures int            `json:"inspected_structures"`
	AcceptedStructures  int            `json:"accepted_structures"`
	AcceptedAreaSqm     int            `json:"accepted_area_sqm"`
	PendingStructures   int            `json:"pending_structures"`
	ByStatus            map[string]int `json:"by_status"`
	AcceptedAreaPercent int            `json:"accepted_area_percent"`
}

func (e *env) zoneProgress(zoneID string) progressBody {
	e.t.Helper()
	rec := e.do(http.MethodGet, "/api/zones/"+zoneID+"/progress", nil)
	e.expectStatus(rec, http.StatusOK, "progress of zone "+zoneID)
	var body progressBody
	e.decodeBody(rec, &body)
	return body
}

// structureBody is the decoded shape of a structure response.
type structureBody struct {
	ID      string `json:"id"`
	ZoneID  string `json:"zone_id"`
	Name    string `json:"name"`
	AreaSqm int    `json:"area_sqm"`
	Status  string `json:"status"`
}
