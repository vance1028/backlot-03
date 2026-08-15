package exportx_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backlot/internal/errs"
	"backlot/internal/exportx"
	"backlot/internal/model"
)

// failingRender writes a few bytes and then reports a failure, the way a call
// sheet renderer aborts when it hits a scene it cannot render.
func failingRender(sentinel error) func(io.Writer) error {
	return func(w io.Writer) error {
		if _, err := w.Write([]byte("scene,structure_id\n12,ST-00001\n")); err != nil {
			return err
		}
		return sentinel
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(raw)
}

func mustNotExist(t *testing.T, path, what string) {
	t.Helper()
	if _, err := os.Stat(path); err == nil {
		t.Fatalf("%s: %s still exists, content = %q", what, path, readFile(t, path))
	} else if !os.IsNotExist(err) {
		t.Fatalf("%s: stat %s: %v", what, path, err)
	}
}

// TestWriteAtomicPublishesOnlyASuccessfulRender checks the contract of the
// atomic writer: the destination is only written when the whole artefact could
// be rendered.
func TestWriteAtomicPublishesOnlyASuccessfulRender(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "callsheet.csv")
	sentinel := errors.New("scene 22 cannot be rendered")

	err := exportx.WriteAtomic(path, failingRender(sentinel))
	if err == nil {
		t.Fatal("write: want the render failure, got nil")
	}
	if !errors.Is(err, sentinel) {
		t.Fatalf("write: err = %v, want the render failure", err)
	}
	mustNotExist(t, path, "a failed render must not publish the artefact")
	mustNotExist(t, path+exportx.PartSuffix, "a failed render must not leave the temporary file behind")
}

// TestWriteAtomicKeepsThePreviousArtefact checks that a failed export does not
// destroy the artefact a previous successful export produced.
func TestWriteAtomicKeepsThePreviousArtefact(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "callsheet.csv")
	good := "scene,structure_id\n12,ST-00001\n13,ST-00002\n14,ST-00004\n"

	if err := exportx.WriteAtomic(path, func(w io.Writer) error {
		_, err := w.Write([]byte(good))
		return err
	}); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if got := readFile(t, path); got != good {
		t.Fatalf("first write produced %q, want %q", got, good)
	}

	sentinel := errors.New("scene 22 cannot be rendered")
	if err := exportx.WriteAtomic(path, failingRender(sentinel)); !errors.Is(err, sentinel) {
		t.Fatalf("second write: err = %v, want the render failure", err)
	}
	if got := readFile(t, path); got != good {
		t.Fatalf("a failed export overwrote the previous artefact: %q, want %q", got, good)
	}
	mustNotExist(t, path+exportx.PartSuffix, "a failed render must not leave the temporary file behind")
}

// TestWriteAtomicWritesTheWholeArtefact is the happy path.
func TestWriteAtomicWritesTheWholeArtefact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "structures.csv")
	payload := "id,name\nST-00001,主街商铺 A 排\n"

	if err := exportx.WriteAtomic(path, func(w io.Writer) error {
		_, err := w.Write([]byte(payload))
		return err
	}); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got := readFile(t, path); got != payload {
		t.Fatalf("content = %q, want %q", got, payload)
	}
	mustNotExist(t, path+exportx.PartSuffix, "a successful render must not leave the temporary file behind")
}

// TestWriteAtomicRejectsBadArguments covers the guarded arguments.
func TestWriteAtomicRejectsBadArguments(t *testing.T) {
	if err := exportx.WriteAtomic("", func(io.Writer) error { return nil }); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("empty path: err = %v, want invalid", err)
	}
	path := filepath.Join(t.TempDir(), "out.csv")
	if err := exportx.WriteAtomic(path, nil); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("nil renderer: err = %v, want invalid", err)
	}
	mustNotExist(t, path, "a rejected request must not create the artefact")
}

// TestCallSheetExportStopsOnASetThatIsNotReady checks the end to end behaviour of
// the call sheet export: a scene planned on a set that has not passed acceptance
// aborts the export and leaves no artefact behind.
func TestCallSheetExportStopsOnASetThatIsNotReady(t *testing.T) {
	accepted := &model.SetStructure{
		ID: "ST-00001", ZoneID: "Z-MIDEAST", Name: "主街商铺 A 排", AreaSqm: 6_400,
		Status: model.StatusInspected,
		Acceptance: &model.Acceptance{
			Inspector: "张工", Date: "2026-03-01", Passed: true,
		},
	}
	building := &model.SetStructure{
		ID: "ST-00006", ZoneID: "Z-MIDEAST", Name: "临街民居 B 组", AreaSqm: 5_900,
		Status: model.StatusBuilding,
	}
	lookup := func(id string) (*model.SetStructure, error) {
		switch id {
		case accepted.ID:
			return accepted, nil
		case building.ID:
			return building, nil
		default:
			return nil, errs.ErrNotFound
		}
	}

	day := &model.ShootDay{
		ID: "SD-0002", ProductionID: "P-DRAGON", Date: "2026-03-03", Unit: "B 组",
		Scenes: []model.Scene{
			{Number: "21", StructureID: accepted.ID, Synopsis: "主街", Pages: 3},
			{Number: "22", StructureID: building.ID, Synopsis: "民居", Pages: 2},
		},
	}

	path := filepath.Join(t.TempDir(), "SD-0002.csv")
	err := exportx.WriteAtomic(path, func(w io.Writer) error {
		return exportx.WriteCallSheet(w, exportx.FormatCSV, day, lookup)
	})
	if err == nil {
		t.Fatal("export: want an error for the set that is not ready, got nil")
	}
	if !errors.Is(err, errs.ErrNotReady) {
		t.Fatalf("export: err = %v, want a prerequisite error", err)
	}
	if !strings.Contains(err.Error(), "22") {
		t.Fatalf("export: err = %v, want the offending scene number", err)
	}
	mustNotExist(t, path, "a call sheet that could not be rendered must not be published")
	mustNotExist(t, path+exportx.PartSuffix, "the temporary file has to be cleaned up")
}

// TestCallSheetExportOfAReadyDay is the happy path of the call sheet export.
func TestCallSheetExportOfAReadyDay(t *testing.T) {
	accepted := &model.SetStructure{
		ID: "ST-00001", ZoneID: "Z-MIDEAST", Name: "主街商铺 A 排", AreaSqm: 6_400,
		Status:     model.StatusInspected,
		Acceptance: &model.Acceptance{Inspector: "张工", Date: "2026-03-01", Passed: true},
	}
	lookup := func(string) (*model.SetStructure, error) { return accepted, nil }
	day := &model.ShootDay{
		ID: "SD-0001", ProductionID: "P-DRAGON", Date: "2026-03-02",
		Scenes: []model.Scene{{Number: "12", StructureID: accepted.ID, Pages: 3}},
	}

	path := filepath.Join(t.TempDir(), "SD-0001.csv")
	if err := exportx.WriteAtomic(path, func(w io.Writer) error {
		return exportx.WriteCallSheet(w, exportx.FormatCSV, day, lookup)
	}); err != nil {
		t.Fatalf("export: %v", err)
	}
	content := readFile(t, path)
	if !strings.HasPrefix(content, "scene,structure_id,structure_name") {
		t.Fatalf("content = %q", content)
	}
	if !strings.Contains(content, "12,ST-00001") {
		t.Fatalf("content = %q", content)
	}
}

// TestCallSheetExportStopsOnAMissingStructure checks the other abort reason.
func TestCallSheetExportStopsOnAMissingStructure(t *testing.T) {
	lookup := func(string) (*model.SetStructure, error) { return nil, errs.ErrNotFound }
	day := &model.ShootDay{
		ID: "SD-0003", ProductionID: "P-DRAGON", Date: "2026-03-04",
		Scenes: []model.Scene{{Number: "31", StructureID: "ST-99999", Pages: 1}},
	}

	path := filepath.Join(t.TempDir(), "SD-0003.csv")
	err := exportx.WriteAtomic(path, func(w io.Writer) error {
		return exportx.WriteCallSheet(w, exportx.FormatCSV, day, lookup)
	})
	if !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("export: err = %v, want not found", err)
	}
	mustNotExist(t, path, "a call sheet with a dangling reference must not be published")
}
