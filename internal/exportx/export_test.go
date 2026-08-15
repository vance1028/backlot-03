package exportx_test

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"backlot/internal/errs"
	"backlot/internal/exportx"
	"backlot/internal/model"
)

func demoStructures() []*model.SetStructure {
	return []*model.SetStructure{
		{
			ID: "ST-00001", ZoneID: "Z-MIDEAST", Name: "主街商铺 A 排", Kind: "shopfront",
			AreaSqm: 6_400, Floors: 2, Status: model.StatusInspected,
			Acceptance: &model.Acceptance{Inspector: "张工", Date: "2026-03-01", Passed: true},
		},
		{
			ID: "ST-00006", ZoneID: "Z-MIDEAST", Name: "临街民居 B 组", Kind: "residence",
			AreaSqm: 5_900, Floors: 2, Status: model.StatusBuilding,
		},
	}
}

func TestParseFormat(t *testing.T) {
	for _, name := range []string{"csv", "json"} {
		if _, err := exportx.ParseFormat(name); err != nil {
			t.Fatalf("parse %q: %v", name, err)
		}
	}
	if _, err := exportx.ParseFormat("xlsx"); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("parse xlsx: err = %v, want invalid", err)
	}
}

func TestWriteStructuresCSV(t *testing.T) {
	var buf bytes.Buffer
	if err := exportx.WriteStructures(&buf, exportx.FormatCSV, demoStructures()); err != nil {
		t.Fatalf("write: %v", err)
	}
	rows, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want header plus two structures", len(rows))
	}
	if rows[0][0] != "id" || rows[0][7] != "accepted" {
		t.Fatalf("header = %v", rows[0])
	}
	if rows[1][7] != "true" || rows[1][8] != "张工" || rows[1][9] != "2026-03-01" {
		t.Fatalf("accepted structure row = %v", rows[1])
	}
	if rows[2][7] != "false" || rows[2][8] != "" || rows[2][9] != "" {
		t.Fatalf("a structure that was never inspected must have empty acceptance columns: %v", rows[2])
	}
}

func TestWriteStructuresJSONAndUnknownFormat(t *testing.T) {
	var buf bytes.Buffer
	if err := exportx.WriteStructures(&buf, exportx.FormatJSON, demoStructures()); err != nil {
		t.Fatalf("write: %v", err)
	}
	if !strings.Contains(buf.String(), `"id": "ST-00001"`) {
		t.Fatalf("json output = %s", buf.String())
	}
	if err := exportx.WriteStructures(&buf, exportx.Format("pdf"), nil); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("unknown format: err = %v, want invalid", err)
	}
}

func TestWriteCallSheetJSON(t *testing.T) {
	structures := demoStructures()
	lookup := func(id string) (*model.SetStructure, error) {
		for _, structure := range structures {
			if structure.ID == id {
				return structure, nil
			}
		}
		return nil, errs.ErrNotFound
	}
	day := &model.ShootDay{
		ID: "SD-0001", ProductionID: "P-DRAGON", Date: "2026-03-02", Unit: "A 组",
		Scenes: []model.Scene{{Number: "12", StructureID: "ST-00001", Synopsis: "主街追车", Pages: 3}},
	}

	var buf bytes.Buffer
	if err := exportx.WriteCallSheet(&buf, exportx.FormatJSON, day, lookup); err != nil {
		t.Fatalf("write: %v", err)
	}
	var decoded struct {
		ShootDayID string `json:"shoot_day_id"`
		Date       string `json:"date"`
		Scenes     []struct {
			Scene         string `json:"scene"`
			StructureName string `json:"structure_name"`
			Pages         int    `json:"pages"`
		} `json:"scenes"`
	}
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("decode %q: %v", buf.String(), err)
	}
	if decoded.ShootDayID != "SD-0001" || decoded.Date != "2026-03-02" {
		t.Fatalf("call sheet = %+v", decoded)
	}
	if len(decoded.Scenes) != 1 || decoded.Scenes[0].StructureName != "主街商铺 A 排" {
		t.Fatalf("scenes = %+v", decoded.Scenes)
	}
}

func TestWriteCallSheetRejectsBadArguments(t *testing.T) {
	var buf bytes.Buffer
	lookup := func(string) (*model.SetStructure, error) { return nil, errs.ErrNotFound }

	if err := exportx.WriteCallSheet(&buf, exportx.FormatCSV, nil, lookup); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("nil day: err = %v, want invalid", err)
	}
	day := &model.ShootDay{ID: "SD-0001"}
	if err := exportx.WriteCallSheet(&buf, exportx.FormatCSV, day, nil); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("nil lookup: err = %v, want invalid", err)
	}
	if err := exportx.WriteCallSheet(&buf, exportx.Format("pdf"), day, lookup); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("unknown format: err = %v, want invalid", err)
	}
}

func TestWriteRunningTotalsCSV(t *testing.T) {
	var buf bytes.Buffer
	rows := []exportx.RunningTotalRow{
		{DayIndex: 1, Date: "2026-07-31", Kind: "preview", Gross: 12_000_000, Cumulative: 12_000_000, Admissions: 280_000},
		{DayIndex: 2, Date: "2026-08-01", Kind: "regular", Gross: 48_000_000, Cumulative: 60_000_000, Admissions: 1_150_000},
	}
	if err := exportx.WriteRunningTotals(&buf, exportx.FormatCSV, rows); err != nil {
		t.Fatalf("write: %v", err)
	}
	parsed, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(parsed) != 3 {
		t.Fatalf("rows = %d, want header plus two days", len(parsed))
	}
	if parsed[0][4] != "cumulative" {
		t.Fatalf("header = %v", parsed[0])
	}
	if parsed[2][4] != "60000000" {
		t.Fatalf("cumulative column = %q, want 60000000", parsed[2][4])
	}
	if err := exportx.WriteRunningTotals(&buf, exportx.Format("pdf"), rows); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("unknown format: err = %v, want invalid", err)
	}
}
