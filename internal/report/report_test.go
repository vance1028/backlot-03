package report_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"backlot/internal/boxoffice"
	"backlot/internal/construction"
	"backlot/internal/errs"
	"backlot/internal/exportx"
	"backlot/internal/model"
	"backlot/internal/report"
	"backlot/internal/schedule"
	"backlot/internal/seed"
	"backlot/internal/store"
)

var reportNow = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

type env struct {
	store        *store.Store
	construction *construction.Service
	schedule     *schedule.Service
	boxOffice    *boxoffice.Service
	report       *report.Service
}

func newEnv(t *testing.T) *env {
	t.Helper()
	clock := func() time.Time { return reportNow }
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
	return &env{
		store:        st,
		construction: con,
		schedule:     sch,
		boxOffice:    box,
		report:       report.New(st, con, sch, box),
	}
}

func TestOverviewJoinsTheZones(t *testing.T) {
	env := newEnv(t)
	overview, err := env.report.Overview()
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if overview.Zones != 3 || overview.Stages != 3 {
		t.Fatalf("overview = %+v, want 3 zones and 3 stages", overview)
	}
	if overview.Structures != 12 {
		t.Fatalf("structures = %d, want 12", overview.Structures)
	}
	if len(overview.Zone) != 3 {
		t.Fatalf("zone rows = %d, want 3", len(overview.Zone))
	}
	if overview.ShootDays != 2 {
		t.Fatalf("shoot days = %d, want 2", overview.ShootDays)
	}
	if overview.Bookings != 0 || overview.Waitlisted != 0 {
		t.Fatalf("overview = %+v, want no bookings yet", overview)
	}
}

func TestWallAnnouncesTheHighestMilestone(t *testing.T) {
	env := newEnv(t)
	wall, err := env.report.Wall(seed.ProductionID)
	if err != nil {
		t.Fatalf("wall: %v", err)
	}
	if wall.Title != "欢迎来龙餐馆" {
		t.Fatalf("title = %q", wall.Title)
	}
	if wall.TotalGross != 5*model.Yi {
		t.Fatalf("total = %d, want five hundred million", wall.TotalGross)
	}
	if len(wall.Reached) != 3 || len(wall.Pending) != 0 {
		t.Fatalf("wall = %d reached / %d pending, want 3 / 0", len(wall.Reached), len(wall.Pending))
	}
	if !strings.Contains(wall.Headline, "5.00亿") {
		t.Fatalf("headline = %q, want the five hundred million milestone", wall.Headline)
	}
	if !strings.Contains(wall.Headline, "2026-08-08") {
		t.Fatalf("headline = %q, want the day the milestone was reached", wall.Headline)
	}
}

func TestWallOfAPictureWithoutReports(t *testing.T) {
	env := newEnv(t)
	wall, err := env.report.Wall("P-HARBOR")
	if err != nil {
		t.Fatalf("wall: %v", err)
	}
	if len(wall.Reached) != 0 || len(wall.Pending) != 3 {
		t.Fatalf("wall = %d reached / %d pending, want 0 / 3", len(wall.Reached), len(wall.Pending))
	}
	if wall.Headline != "尚未达成里程碑" {
		t.Fatalf("headline = %q", wall.Headline)
	}
	if _, err := env.report.Wall("P-NOPE"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("unknown picture: err = %v, want not found", err)
	}
}

func TestReadinessListsTheBlockers(t *testing.T) {
	env := newEnv(t)

	ready, err := env.report.Readiness("SD-0001")
	if err != nil {
		t.Fatalf("readiness: %v", err)
	}
	if !ready.Ready || len(ready.Blockers) != 0 {
		t.Fatalf("SD-0001 = %+v, want a day that can go ahead", ready)
	}
	if ready.Scenes != 3 || ready.Pages != 9 {
		t.Fatalf("SD-0001 = %+v, want 3 scenes and 9 pages", ready)
	}

	blocked, err := env.report.Readiness("SD-0002")
	if err != nil {
		t.Fatalf("readiness: %v", err)
	}
	if blocked.Ready {
		t.Fatal("SD-0002 shoots on a set that is still being built, so it cannot go ahead")
	}
	if len(blocked.Blockers) != 1 || !strings.Contains(blocked.Blockers[0], "scene 22") {
		t.Fatalf("blockers = %v, want the scene on the unfinished set", blocked.Blockers)
	}

	if _, err := env.report.Readiness("SD-9999"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("unknown shoot day: err = %v, want not found", err)
	}
}

func TestStageLoadsFollowTheBookings(t *testing.T) {
	env := newEnv(t)

	if _, err := env.schedule.Book(schedule.BookRequest{
		StageID: "S-01", ProductionID: seed.ProductionID, Date: "2026-03-10", StartHour: 9, EndHour: 12,
	}); err != nil {
		t.Fatalf("book: %v", err)
	}
	if _, err := env.schedule.Reserve(schedule.BookRequest{
		StageID: "S-01", ProductionID: "P-HARBOR", Date: "2026-03-10", StartHour: 10, EndHour: 13,
	}); err != nil {
		t.Fatalf("reserve: %v", err)
	}

	loads := env.report.StageLoads()
	if len(loads) != 3 {
		t.Fatalf("loads = %d, want 3", len(loads))
	}
	if loads[0].StageID != "S-01" {
		t.Fatalf("loads are not sorted: %+v", loads)
	}
	if loads[0].Bookings != 1 || loads[0].BookedHour != 3 || loads[0].Waitlisted != 1 {
		t.Fatalf("S-01 load = %+v, want one booking of three hours and one waitlist entry", loads[0])
	}
	if loads[1].Bookings != 0 {
		t.Fatalf("S-02 load = %+v, want no bookings", loads[1])
	}
}

func TestExportStructuresWritesTheZone(t *testing.T) {
	env := newEnv(t)
	path := filepath.Join(t.TempDir(), "mideast.csv")

	if err := env.report.ExportStructures("Z-MIDEAST", exportx.FormatCSV, path); err != nil {
		t.Fatalf("export: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	content := string(raw)
	if !strings.HasPrefix(content, "id,zone_id,name") {
		t.Fatalf("content = %q", content)
	}
	if strings.Count(content, "Z-MIDEAST") != 8 {
		t.Fatalf("content should list the eight structures of the zone: %q", content)
	}

	if err := env.report.ExportStructures("Z-NOPE", exportx.FormatCSV, path); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("unknown zone: err = %v, want not found", err)
	}
}

func TestExportRunningTotalsWritesTheRun(t *testing.T) {
	env := newEnv(t)
	path := filepath.Join(t.TempDir(), "totals.csv")

	if err := env.report.ExportRunningTotals(seed.ProductionID, exportx.FormatCSV, path); err != nil {
		t.Fatalf("export: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if !strings.Contains(string(raw), "500000000") {
		t.Fatalf("content should end at five hundred million: %q", string(raw))
	}
}

func TestExportCallSheetOfAReadyDay(t *testing.T) {
	env := newEnv(t)
	path := filepath.Join(t.TempDir(), "SD-0001.csv")

	if err := env.report.ExportCallSheet("SD-0001", exportx.FormatCSV, path); err != nil {
		t.Fatalf("export: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	content := string(raw)
	for _, scene := range []string{"12", "13", "14"} {
		if !strings.Contains(content, "\n"+scene+",") {
			t.Fatalf("content is missing scene %s: %q", scene, content)
		}
	}

	if err := env.report.ExportCallSheet("SD-9999", exportx.FormatCSV, path); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("unknown shoot day: err = %v, want not found", err)
	}
}
