// Package exportx renders backlot artefacts as CSV or JSON and writes them to
// disk atomically.
package exportx

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"backlot/internal/errs"
	"backlot/internal/model"
)

// Format is an output encoding.
type Format string

// Supported output formats.
const (
	FormatCSV  Format = "csv"
	FormatJSON Format = "json"
)

// ParseFormat validates a format name.
func ParseFormat(name string) (Format, error) {
	switch Format(name) {
	case FormatCSV:
		return FormatCSV, nil
	case FormatJSON:
		return FormatJSON, nil
	default:
		return "", fmt.Errorf("export: unknown format %q: %w", name, errs.ErrInvalid)
	}
}

// PartSuffix is appended to the temporary file WriteAtomic renders into.
const PartSuffix = ".part"

// WriteAtomic renders the artefact into a temporary file next to path and moves
// it into place only once the rendering finished successfully.
//
// A failed rendering leaves the destination untouched: the half written
// temporary file is removed and the failure is reported to the caller.
func WriteAtomic(path string, render func(io.Writer) error) (err error) {
	if path == "" {
		return fmt.Errorf("export: path is required: %w", errs.ErrInvalid)
	}
	if render == nil {
		return fmt.Errorf("export %s: renderer is required: %w", path, errs.ErrInvalid)
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
			return fmt.Errorf("export: create %s: %w", dir, mkErr)
		}
	}

	tmp := path + PartSuffix
	file, openErr := os.Create(tmp)
	if openErr != nil {
		return fmt.Errorf("export: create %s: %w", tmp, openErr)
	}
	defer func() {
		closeErr := file.Close()
		if err == nil && closeErr != nil {
			err = fmt.Errorf("export: close %s: %w", tmp, closeErr)
		}
		if err != nil {
			_ = os.Remove(tmp)
			return
		}
		if renameErr := os.Rename(tmp, path); renameErr != nil {
			err = fmt.Errorf("export: move %s into place: %w", path, renameErr)
		}
	}()

	return render(file)
}

var structureHeader = []string{
	"id", "zone_id", "name", "kind", "area_sqm", "floors", "status", "accepted", "inspector", "inspected_on",
}

// WriteStructures renders the structures of a practical set.
func WriteStructures(w io.Writer, format Format, structures []*model.SetStructure) error {
	switch format {
	case FormatJSON:
		return writeJSON(w, structures)
	case FormatCSV:
		cw := csv.NewWriter(w)
		if err := cw.Write(structureHeader); err != nil {
			return fmt.Errorf("export structures: header: %w", err)
		}
		for _, structure := range structures {
			inspector, inspectedOn := "", ""
			if structure.Inspected() {
				inspector = structure.Acceptance.Inspector
				inspectedOn = structure.Acceptance.Date
			}
			if err := cw.Write([]string{
				structure.ID,
				structure.ZoneID,
				structure.Name,
				structure.Kind,
				strconv.Itoa(structure.AreaSqm),
				strconv.Itoa(structure.Floors),
				string(structure.Status),
				strconv.FormatBool(structure.Accepted()),
				inspector,
				inspectedOn,
			}); err != nil {
				return fmt.Errorf("export structure %s: %w", structure.ID, err)
			}
		}
		cw.Flush()
		if err := cw.Error(); err != nil {
			return fmt.Errorf("export structures: flush: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("export structures: unsupported format %q: %w", format, errs.ErrInvalid)
	}
}

// StructureLookup resolves the set structure a scene is shot on.
type StructureLookup func(id string) (*model.SetStructure, error)

var callSheetHeader = []string{
	"scene", "structure_id", "structure_name", "zone_id", "pages", "synopsis",
}

// WriteCallSheet renders the call sheet of one shooting day.
//
// Every scene has to name a structure that exists and that already passed
// acceptance; the first scene that does not aborts the rendering.
func WriteCallSheet(w io.Writer, format Format, day *model.ShootDay, lookup StructureLookup) error {
	if day == nil {
		return fmt.Errorf("call sheet: shoot day is required: %w", errs.ErrInvalid)
	}
	if lookup == nil {
		return fmt.Errorf("call sheet %s: lookup is required: %w", day.ID, errs.ErrInvalid)
	}
	if format != FormatCSV && format != FormatJSON {
		return fmt.Errorf("call sheet %s: unsupported format %q: %w", day.ID, format, errs.ErrInvalid)
	}

	type row struct {
		Scene         string `json:"scene"`
		StructureID   string `json:"structure_id"`
		StructureName string `json:"structure_name"`
		ZoneID        string `json:"zone_id"`
		Pages         int    `json:"pages"`
		Synopsis      string `json:"synopsis,omitempty"`
	}

	var cw *csv.Writer
	if format == FormatCSV {
		cw = csv.NewWriter(w)
		if err := cw.Write(callSheetHeader); err != nil {
			return fmt.Errorf("call sheet %s: header: %w", day.ID, err)
		}
		cw.Flush()
		if err := cw.Error(); err != nil {
			return fmt.Errorf("call sheet %s: header flush: %w", day.ID, err)
		}
	}

	rows := make([]row, 0, len(day.Scenes))
	for _, scene := range day.Scenes {
		structure, err := lookup(scene.StructureID)
		if err != nil {
			return fmt.Errorf("call sheet %s: scene %s: structure %s: %w",
				day.ID, scene.Number, scene.StructureID, err)
		}
		if !structure.Accepted() {
			return fmt.Errorf("call sheet %s: scene %s: structure %s has not passed acceptance: %w",
				day.ID, scene.Number, structure.ID, errs.ErrNotReady)
		}
		current := row{
			Scene:         scene.Number,
			StructureID:   structure.ID,
			StructureName: structure.Name,
			ZoneID:        structure.ZoneID,
			Pages:         scene.Pages,
			Synopsis:      scene.Synopsis,
		}
		if format == FormatCSV {
			if err := cw.Write([]string{
				current.Scene,
				current.StructureID,
				current.StructureName,
				current.ZoneID,
				strconv.Itoa(current.Pages),
				current.Synopsis,
			}); err != nil {
				return fmt.Errorf("call sheet %s: scene %s: %w", day.ID, scene.Number, err)
			}
			cw.Flush()
			if err := cw.Error(); err != nil {
				return fmt.Errorf("call sheet %s: scene %s flush: %w", day.ID, scene.Number, err)
			}
			continue
		}
		rows = append(rows, current)
	}

	if format == FormatJSON {
		return writeJSON(w, map[string]any{
			"shoot_day_id":  day.ID,
			"production_id": day.ProductionID,
			"date":          day.Date,
			"unit":          day.Unit,
			"scenes":        rows,
		})
	}
	return nil
}

var runningTotalHeader = []string{"day_index", "date", "kind", "gross", "cumulative", "admissions"}

// RunningTotalRow is the shape WriteRunningTotals renders.
type RunningTotalRow struct {
	DayIndex   int    `json:"day_index"`
	Date       string `json:"date"`
	Kind       string `json:"kind"`
	Gross      int64  `json:"gross"`
	Cumulative int64  `json:"cumulative"`
	Admissions int    `json:"admissions"`
}

// WriteRunningTotals renders the cumulative box office of a picture.
func WriteRunningTotals(w io.Writer, format Format, rows []RunningTotalRow) error {
	switch format {
	case FormatJSON:
		return writeJSON(w, rows)
	case FormatCSV:
		cw := csv.NewWriter(w)
		if err := cw.Write(runningTotalHeader); err != nil {
			return fmt.Errorf("export running totals: header: %w", err)
		}
		for _, row := range rows {
			if err := cw.Write([]string{
				strconv.Itoa(row.DayIndex),
				row.Date,
				row.Kind,
				strconv.FormatInt(row.Gross, 10),
				strconv.FormatInt(row.Cumulative, 10),
				strconv.Itoa(row.Admissions),
			}); err != nil {
				return fmt.Errorf("export running total %s: %w", row.Date, err)
			}
		}
		cw.Flush()
		if err := cw.Error(); err != nil {
			return fmt.Errorf("export running totals: flush: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("export running totals: unsupported format %q: %w", format, errs.ErrInvalid)
	}
}

func writeJSON(w io.Writer, payload any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(payload); err != nil {
		return fmt.Errorf("export: encode json: %w", err)
	}
	return nil
}
