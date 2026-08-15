package construction_test

import (
	"errors"
	"testing"
	"time"

	"backlot/internal/construction"
	"backlot/internal/errs"
	"backlot/internal/model"
	"backlot/internal/store"
)

var buildNow = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

func newConstruction(t *testing.T) (*construction.Service, *store.Store) {
	t.Helper()
	st := store.New()
	zones := []model.Zone{
		{ID: "Z-MIDEAST", Name: "中东街区实景", PlannedAreaSqm: 103_000, PlannedStructures: 212},
		{ID: "Z-EMPTY", Name: "预留片区", PlannedAreaSqm: 5_000, PlannedStructures: 10},
	}
	for _, zone := range zones {
		if err := st.PutZone(zone); err != nil {
			t.Fatalf("put zone: %v", err)
		}
	}
	return construction.New(st, func() time.Time { return buildNow }), st
}

func TestAddValidatesTheRequest(t *testing.T) {
	svc, _ := newConstruction(t)

	cases := []struct {
		name    string
		request construction.AddRequest
		wantIs  error
	}{
		{"no name", construction.AddRequest{ZoneID: "Z-MIDEAST", AreaSqm: 100}, errs.ErrInvalid},
		{"no area", construction.AddRequest{ZoneID: "Z-MIDEAST", Name: "商铺"}, errs.ErrInvalid},
		{"negative area", construction.AddRequest{ZoneID: "Z-MIDEAST", Name: "商铺", AreaSqm: -1}, errs.ErrInvalid},
		{"unknown zone", construction.AddRequest{ZoneID: "Z-NOPE", Name: "商铺", AreaSqm: 100}, errs.ErrNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.Add(tc.request); !errors.Is(err, tc.wantIs) {
				t.Fatalf("err = %v, want %v", err, tc.wantIs)
			}
		})
	}

	structure, err := svc.Add(construction.AddRequest{ZoneID: "Z-MIDEAST", Name: "  商铺 A 排 ", AreaSqm: 6_400})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if structure.ID != "ST-00001" {
		t.Fatalf("id = %q, want ST-00001", structure.ID)
	}
	if structure.Name != "商铺 A 排" {
		t.Fatalf("name = %q, want the trimmed name", structure.Name)
	}
	if structure.Floors != 1 {
		t.Fatalf("floors = %d, want the default of 1", structure.Floors)
	}
	if structure.Status != model.StatusPlanned {
		t.Fatalf("status = %q, want planned", structure.Status)
	}
	if structure.Accepted() || structure.Inspected() {
		t.Fatal("a freshly added structure must be neither inspected nor accepted")
	}
}

func TestTransitionTable(t *testing.T) {
	allowed := map[model.BuildStatus][]model.BuildStatus{
		model.StatusPlanned:   {model.StatusBuilding},
		model.StatusBuilding:  {model.StatusInspected},
		model.StatusInspected: {model.StatusBuilding, model.StatusStruck},
		model.StatusStruck:    {},
	}
	for from, targets := range allowed {
		want := map[model.BuildStatus]bool{}
		for _, to := range targets {
			want[to] = true
		}
		for _, to := range model.KnownBuildStatuses() {
			if got := construction.CanTransition(from, to); got != want[to] {
				t.Errorf("CanTransition(%s, %s) = %t, want %t", from, to, got, want[to])
			}
		}
	}
}

func TestAdvanceAndInspectWalkTheWorkflow(t *testing.T) {
	svc, _ := newConstruction(t)
	structure, err := svc.Add(construction.AddRequest{ZoneID: "Z-MIDEAST", Name: "龙餐馆主楼", AreaSqm: 3_800, Floors: 3})
	if err != nil {
		t.Fatalf("add: %v", err)
	}

	if _, err := svc.Inspect(structure.ID, construction.InspectRequest{Inspector: "张工", Passed: true}); !errors.Is(err, errs.ErrIllegalTransition) {
		t.Fatalf("inspect a planned structure: err = %v, want an illegal transition", err)
	}
	if _, err := svc.Advance(structure.ID, model.StatusInspected); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("advance to inspected: err = %v, want invalid", err)
	}
	if _, err := svc.Advance(structure.ID, model.BuildStatus("painted")); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("unknown status: err = %v, want invalid", err)
	}

	if _, err := svc.Advance(structure.ID, model.StatusBuilding); err != nil {
		t.Fatalf("advance to building: %v", err)
	}
	if _, err := svc.Inspect(structure.ID, construction.InspectRequest{Inspector: "  "}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("inspect without an inspector: err = %v, want invalid", err)
	}
	if _, err := svc.Inspect(structure.ID, construction.InspectRequest{Inspector: "张工", Passed: false}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("failed inspection without findings: err = %v, want invalid", err)
	}

	failed, err := svc.Inspect(structure.ID, construction.InspectRequest{
		Inspector: "张工", Passed: false, Findings: []string{"承重需复核"},
	})
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if failed.Status != model.StatusInspected {
		t.Fatalf("status = %q, want inspected", failed.Status)
	}
	if failed.Accepted() {
		t.Fatal("a failed inspection must not accept the structure")
	}
	if !failed.Inspected() || failed.Acceptance.Date != "2026-03-01" {
		t.Fatalf("acceptance = %+v, want the inspection date of the fixed clock", failed.Acceptance)
	}

	// Rework: back to building drops the acceptance record.
	rework, err := svc.Advance(structure.ID, model.StatusBuilding)
	if err != nil {
		t.Fatalf("advance to building: %v", err)
	}
	if rework.Inspected() {
		t.Fatal("reworking a structure has to drop its acceptance record")
	}

	passed, err := svc.Inspect(structure.ID, construction.InspectRequest{Inspector: "张工", Passed: true})
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if !passed.Accepted() {
		t.Fatal("the structure has to be accepted after a passing inspection")
	}

	if _, err := svc.Advance(structure.ID, model.StatusStruck); err != nil {
		t.Fatalf("advance to struck: %v", err)
	}
	if _, err := svc.Advance(structure.ID, model.StatusBuilding); !errors.Is(err, errs.ErrIllegalTransition) {
		t.Fatalf("advance a struck structure: err = %v, want an illegal transition", err)
	}
}

func TestUnknownStructureIsReportedAsNotFound(t *testing.T) {
	svc, _ := newConstruction(t)
	if _, err := svc.Get("ST-99999"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("get: err = %v, want not found", err)
	}
	if _, err := svc.Advance("ST-99999", model.StatusBuilding); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("advance: err = %v, want not found", err)
	}
	if _, err := svc.Inspect("ST-99999", construction.InspectRequest{Inspector: "张工", Passed: true}); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("inspect: err = %v, want not found", err)
	}
	if err := svc.EnsureReady("ST-99999"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("ensure ready: err = %v, want not found", err)
	}
}

func TestProgressOfAnEmptyZone(t *testing.T) {
	svc, _ := newConstruction(t)
	progress, err := svc.Progress("Z-EMPTY")
	if err != nil {
		t.Fatalf("progress: %v", err)
	}
	if progress.Structures != 0 || progress.AcceptedAreaSqm != 0 || progress.PendingStructures != 0 {
		t.Fatalf("progress = %+v, want an empty zone", progress)
	}
	if progress.AcceptedAreaPercent != 0 {
		t.Fatalf("percent = %d, want 0", progress.AcceptedAreaPercent)
	}
	if _, err := svc.Progress("Z-NOPE"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("unknown zone: err = %v, want not found", err)
	}
}

func TestReadyForShootingAndEnsureReady(t *testing.T) {
	svc, _ := newConstruction(t)

	accepted, err := svc.Add(construction.AddRequest{ZoneID: "Z-MIDEAST", Name: "主街商铺 A 排", AreaSqm: 6_400})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, err := svc.Advance(accepted.ID, model.StatusBuilding); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if _, err := svc.Inspect(accepted.ID, construction.InspectRequest{Inspector: "张工", Passed: true}); err != nil {
		t.Fatalf("inspect: %v", err)
	}

	building, err := svc.Add(construction.AddRequest{ZoneID: "Z-MIDEAST", Name: "临街民居 B 组", AreaSqm: 5_900})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, err := svc.Advance(building.ID, model.StatusBuilding); err != nil {
		t.Fatalf("advance: %v", err)
	}

	ready, err := svc.ReadyForShooting("Z-MIDEAST")
	if err != nil {
		t.Fatalf("ready for shooting: %v", err)
	}
	if len(ready) != 1 || ready[0].ID != accepted.ID {
		t.Fatalf("ready structures = %+v, want only the accepted one", ready)
	}
	if _, err := svc.ReadyForShooting("Z-NOPE"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("unknown zone: err = %v, want not found", err)
	}

	if err := svc.EnsureReady(accepted.ID); err != nil {
		t.Fatalf("ensure ready: %v", err)
	}
	if err := svc.EnsureReady(building.ID); !errors.Is(err, errs.ErrNotReady) {
		t.Fatalf("ensure a structure that is still being built: err = %v, want not ready", err)
	}
}

func TestZoneProgressCoversEveryZone(t *testing.T) {
	svc, _ := newConstruction(t)
	rows, err := svc.ZoneProgress()
	if err != nil {
		t.Fatalf("zone progress: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].ZoneID != "Z-EMPTY" || rows[1].ZoneID != "Z-MIDEAST" {
		t.Fatalf("rows are not sorted by zone: %+v", rows)
	}
}
