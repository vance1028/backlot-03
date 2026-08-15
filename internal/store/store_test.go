package store_test

import (
	"errors"
	"testing"

	"backlot/internal/errs"
	"backlot/internal/model"
	"backlot/internal/store"
)

func TestSequentialIdentifiers(t *testing.T) {
	st := store.New()
	for _, want := range []string{"BK-00001", "BK-00002"} {
		if got := st.NextBookingID(); got != want {
			t.Fatalf("next booking id = %q, want %q", got, want)
		}
	}
	if got := st.NextWaitlistID(); got != "WL-00001" {
		t.Fatalf("next waitlist id = %q, want WL-00001", got)
	}
	if got := st.NextStructureID(); got != "ST-00001" {
		t.Fatalf("next structure id = %q, want ST-00001", got)
	}
}

func TestReferenceDataRoundTrip(t *testing.T) {
	st := store.New()

	if err := st.PutProduction(model.Production{ID: "P-1", Title: "欢迎来龙餐馆"}); err != nil {
		t.Fatalf("put production: %v", err)
	}
	if err := st.PutProduction(model.Production{}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("production without id: err = %v, want invalid", err)
	}
	if _, err := st.Production("P-9"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("unknown production: err = %v, want not found", err)
	}
	if len(st.ListProductions()) != 1 {
		t.Fatal("production listing is wrong")
	}

	if err := st.PutZone(model.Zone{ID: "Z-1", Name: "中东街区实景", PlannedAreaSqm: 103_000}); err != nil {
		t.Fatalf("put zone: %v", err)
	}
	if _, err := st.Zone("Z-9"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("unknown zone: err = %v, want not found", err)
	}

	if err := st.PutStage(model.Stage{ID: "S-1", OpenHour: 8, ShutHour: 22}); err != nil {
		t.Fatalf("put stage: %v", err)
	}
	if _, err := st.Stage("S-9"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("unknown stage: err = %v, want not found", err)
	}
	if len(st.ListStages()) != 1 {
		t.Fatal("stage listing is wrong")
	}
}

func TestStructureReadsAreIsolatedFromTheStore(t *testing.T) {
	st := store.New()
	structure := &model.SetStructure{
		ID: "ST-00001", ZoneID: "Z-1", Name: "龙餐馆主楼", AreaSqm: 3_800,
		Status:     model.StatusInspected,
		Acceptance: &model.Acceptance{Inspector: "张工", Passed: true},
	}
	if err := st.PutStructure(structure); err != nil {
		t.Fatalf("put: %v", err)
	}

	first, err := st.Structure("ST-00001")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	first.Acceptance.Passed = false
	first.AreaSqm = 1

	second, err := st.Structure("ST-00001")
	if err != nil {
		t.Fatalf("read again: %v", err)
	}
	if !second.Accepted() || second.AreaSqm != 3_800 {
		t.Fatalf("the store was mutated through a read: %+v", second)
	}
	if _, err := st.Structure("ST-99999"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("unknown structure: err = %v, want not found", err)
	}
}

func TestUpdateStructureAppliesTheMutation(t *testing.T) {
	st := store.New()
	if err := st.PutStructure(&model.SetStructure{ID: "ST-00001", ZoneID: "Z-1", Status: model.StatusPlanned}); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := st.UpdateStructure("ST-00001", func(s *model.SetStructure) error {
		s.Status = model.StatusBuilding
		return nil
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	stored, err := st.Structure("ST-00001")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if stored.Status != model.StatusBuilding {
		t.Fatalf("status = %q, want building", stored.Status)
	}
	if err := st.UpdateStructure("ST-99999", func(*model.SetStructure) error { return nil }); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("update unknown: err = %v, want not found", err)
	}
}

func TestStructureListingFiltersByZone(t *testing.T) {
	st := store.New()
	for _, structure := range []*model.SetStructure{
		{ID: "ST-00002", ZoneID: "Z-2"},
		{ID: "ST-00001", ZoneID: "Z-1"},
		{ID: "ST-00003", ZoneID: "Z-1"},
	} {
		if err := st.PutStructure(structure); err != nil {
			t.Fatalf("put %s: %v", structure.ID, err)
		}
	}
	if got := len(st.ListStructures("")); got != 3 {
		t.Fatalf("all structures = %d, want 3", got)
	}
	zone := st.ListStructures("Z-1")
	if len(zone) != 2 || zone[0].ID != "ST-00001" {
		t.Fatalf("zone listing is wrong: %+v", zone)
	}
}

func TestBookingRoundTrip(t *testing.T) {
	st := store.New()
	booking := &model.Booking{ID: "BK-00001", StageID: "S-1", Date: "2026-03-10", StartHour: 9, EndHour: 12}
	if err := st.CreateBooking(booking); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := st.CreateBooking(booking); !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("duplicate: err = %v, want conflict", err)
	}
	if _, err := st.Booking("BK-00001"); err != nil {
		t.Fatalf("read: %v", err)
	}
	if _, err := st.Booking("BK-99999"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("unknown booking: err = %v, want not found", err)
	}
	if len(st.ListBookings("S-1")) != 1 || len(st.ListBookings("S-2")) != 0 {
		t.Fatal("booking listing ignores the stage filter")
	}
	if err := st.DeleteBooking("BK-00001"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := st.DeleteBooking("BK-00001"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("delete twice: err = %v, want not found", err)
	}
}

func TestWaitlistPositionsArePerStageAndDay(t *testing.T) {
	st := store.New()
	entries := []*model.WaitlistEntry{
		{ID: "WL-00001", StageID: "S-1", Date: "2026-03-10"},
		{ID: "WL-00002", StageID: "S-1", Date: "2026-03-10"},
		{ID: "WL-00003", StageID: "S-1", Date: "2026-03-11"},
		{ID: "WL-00004", StageID: "S-2", Date: "2026-03-10"},
	}
	wantPositions := []int{1, 2, 1, 1}
	for i, entry := range entries {
		if err := st.AppendWaitlist(entry); err != nil {
			t.Fatalf("append %s: %v", entry.ID, err)
		}
		if entry.Position != wantPositions[i] {
			t.Fatalf("%s position = %d, want %d", entry.ID, entry.Position, wantPositions[i])
		}
	}
	if got := len(st.ListWaitlist("S-1")); got != 3 {
		t.Fatalf("S-1 waitlist = %d, want 3", got)
	}
	if got := len(st.ListWaitlist("")); got != 4 {
		t.Fatalf("whole waitlist = %d, want 4", got)
	}
}

func TestShootDayRoundTrip(t *testing.T) {
	st := store.New()
	days := []*model.ShootDay{
		{ID: "SD-0002", ProductionID: "P-1", Date: "2026-03-03"},
		{ID: "SD-0001", ProductionID: "P-1", Date: "2026-03-02"},
		{ID: "SD-0003", ProductionID: "P-2", Date: "2026-03-04"},
	}
	for _, day := range days {
		if err := st.PutShootDay(day); err != nil {
			t.Fatalf("put %s: %v", day.ID, err)
		}
	}
	listed := st.ListShootDays("P-1")
	if len(listed) != 2 || listed[0].ID != "SD-0001" {
		t.Fatalf("shoot days are not sorted by date: %+v", listed)
	}
	if len(st.ListShootDays("")) != 3 {
		t.Fatal("listing every shoot day is wrong")
	}
	if _, err := st.ShootDay("SD-9999"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("unknown shoot day: err = %v, want not found", err)
	}
}

func TestBoxOfficeAppendValidatesAndDefaults(t *testing.T) {
	st := store.New()
	if err := st.AppendBoxOffice(model.BoxOfficeEntry{ProductionID: "P-1", Date: "2026-08-01", Gross: 10}); err != nil {
		t.Fatalf("append: %v", err)
	}
	entries := st.ListBoxOffice("P-1")
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	if entries[0].Kind != model.ReleaseRegular {
		t.Fatalf("kind = %q, want the regular default", entries[0].Kind)
	}
	if err := st.AppendBoxOffice(model.BoxOfficeEntry{Date: "2026-08-01"}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("entry without production: err = %v, want invalid", err)
	}
	if err := st.AppendBoxOffice(model.BoxOfficeEntry{ProductionID: "P-1", Date: "08/01"}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("malformed date: err = %v, want invalid", err)
	}
	if len(st.ListBoxOffice("P-2")) != 0 {
		t.Fatal("box office listing ignores the production filter")
	}
}
