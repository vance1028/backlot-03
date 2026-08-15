// Package report joins the construction, scheduling and box office numbers into
// the views the production office looks at.
package report

import (
	"fmt"
	"io"
	"sort"

	"backlot/internal/boxoffice"
	"backlot/internal/construction"
	"backlot/internal/errs"
	"backlot/internal/exportx"
	"backlot/internal/model"
	"backlot/internal/schedule"
	"backlot/internal/store"
)

// Service builds the reports and the export artefacts.
type Service struct {
	store        *store.Store
	construction *construction.Service
	schedule     *schedule.Service
	boxOffice    *boxoffice.Service
}

// New builds a report service.
func New(
	st *store.Store,
	con *construction.Service,
	sch *schedule.Service,
	box *boxoffice.Service,
) *Service {
	return &Service{store: st, construction: con, schedule: sch, boxOffice: box}
}

// LotOverview is the film base wide snapshot.
type LotOverview struct {
	Zones      int `json:"zones"`
	Stages     int `json:"stages"`
	Structures int `json:"structures"`

	PlannedAreaSqm  int `json:"planned_area_sqm"`
	BuiltAreaSqm    int `json:"built_area_sqm"`
	AcceptedAreaSqm int `json:"accepted_area_sqm"`

	PlannedStructures   int `json:"planned_structures"`
	AcceptedStructures  int `json:"accepted_structures"`
	PendingStructures   int `json:"pending_structures"`
	AcceptedAreaPercent int `json:"accepted_area_percent"`

	Bookings   int `json:"bookings"`
	Waitlisted int `json:"waitlisted"`
	ShootDays  int `json:"shoot_days"`

	Zone []construction.Progress `json:"zone_progress"`
}

// Overview computes the film base wide snapshot.
func (s *Service) Overview() (LotOverview, error) {
	progress, err := s.construction.ZoneProgress()
	if err != nil {
		return LotOverview{}, fmt.Errorf("overview: %w", err)
	}

	overview := LotOverview{
		Zones:      len(s.store.ListZones()),
		Stages:     len(s.store.ListStages()),
		Bookings:   len(s.schedule.Bookings("")),
		Waitlisted: len(s.schedule.Waitlist("")),
		ShootDays:  len(s.store.ListShootDays("")),
		Zone:       progress,
	}
	for _, zone := range progress {
		overview.Structures += zone.Structures
		overview.PlannedAreaSqm += zone.PlannedAreaSqm
		overview.BuiltAreaSqm += zone.BuiltAreaSqm
		overview.AcceptedAreaSqm += zone.AcceptedAreaSqm
		overview.PlannedStructures += zone.PlannedStructures
		overview.AcceptedStructures += zone.AcceptedStructures
		overview.PendingStructures += zone.PendingStructures
	}
	if overview.PlannedAreaSqm > 0 {
		overview.AcceptedAreaPercent = overview.AcceptedAreaSqm * 100 / overview.PlannedAreaSqm
	}
	return overview, nil
}

// ReleaseWall is what the marketing wall of one picture shows.
type ReleaseWall struct {
	ProductionID string `json:"production_id"`
	Title        string `json:"title"`
	TotalGross   int64  `json:"total_gross"`
	TotalLabel   string `json:"total_label"`
	Days         int    `json:"days"`
	// Headline names the highest milestone that has been reached.
	Headline string `json:"headline"`
	// Reached lists the milestones that have been reached, lowest first.
	Reached []boxoffice.Milestone `json:"reached"`
	// Pending lists the milestones that are still ahead.
	Pending []boxoffice.Milestone `json:"pending"`
}

// Wall builds the marketing wall of one picture.
func (s *Service) Wall(productionID string) (ReleaseWall, error) {
	summary, err := s.boxOffice.Summarize(productionID)
	if err != nil {
		return ReleaseWall{}, err
	}

	wall := ReleaseWall{
		ProductionID: summary.ProductionID,
		Title:        summary.Title,
		TotalGross:   summary.TotalGross,
		TotalLabel:   summary.TotalLabel,
		Days:         summary.Days,
		Reached:      []boxoffice.Milestone{},
		Pending:      []boxoffice.Milestone{},
	}
	for _, milestone := range summary.Milestones {
		if milestone.Reached {
			wall.Reached = append(wall.Reached, milestone)
			continue
		}
		wall.Pending = append(wall.Pending, milestone)
	}
	if latest, ok := summary.LatestMilestone(); ok {
		wall.Headline = fmt.Sprintf("票房突破%s（%s 达成）", latest.Label, latest.ReachedOn)
	} else {
		wall.Headline = "尚未达成里程碑"
	}
	return wall, nil
}

// ExportStructures writes the structures of a zone to path.
func (s *Service) ExportStructures(zoneID string, format exportx.Format, path string) error {
	if _, err := s.store.Zone(zoneID); err != nil {
		return fmt.Errorf("export structures of zone %s: %w", zoneID, err)
	}
	structures := s.construction.List(zoneID)
	return exportx.WriteAtomic(path, func(w io.Writer) error {
		return exportx.WriteStructures(w, format, structures)
	})
}

// ExportCallSheet writes the call sheet of one shooting day to path.
func (s *Service) ExportCallSheet(shootDayID string, format exportx.Format, path string) error {
	day, err := s.store.ShootDay(shootDayID)
	if err != nil {
		return fmt.Errorf("export call sheet %s: %w", shootDayID, err)
	}
	lookup := func(id string) (*model.SetStructure, error) {
		return s.store.Structure(id)
	}
	return exportx.WriteAtomic(path, func(w io.Writer) error {
		return exportx.WriteCallSheet(w, format, day, lookup)
	})
}

// ExportRunningTotals writes the cumulative box office of a picture to path.
func (s *Service) ExportRunningTotals(productionID string, format exportx.Format, path string) error {
	summary, err := s.boxOffice.Summarize(productionID)
	if err != nil {
		return err
	}
	rows := make([]exportx.RunningTotalRow, 0, len(summary.RunningTotals))
	for _, total := range summary.RunningTotals {
		rows = append(rows, exportx.RunningTotalRow{
			DayIndex:   total.DayIndex,
			Date:       total.Date,
			Kind:       string(total.Kind),
			Gross:      total.Gross,
			Cumulative: total.Cumulative,
			Admissions: total.Admissions,
		})
	}
	return exportx.WriteAtomic(path, func(w io.Writer) error {
		return exportx.WriteRunningTotals(w, format, rows)
	})
}

// StageLoad is the booked time of one stage.
type StageLoad struct {
	StageID    string `json:"stage_id"`
	Name       string `json:"name"`
	Bookings   int    `json:"bookings"`
	BookedHour int    `json:"booked_hours"`
	Waitlisted int    `json:"waitlisted"`
}

// StageLoads reports how heavily every stage is booked.
func (s *Service) StageLoads() []StageLoad {
	stages := s.store.ListStages()
	out := make([]StageLoad, 0, len(stages))
	for _, stage := range stages {
		load := StageLoad{StageID: stage.ID, Name: stage.Name}
		for _, booking := range s.schedule.Bookings(stage.ID) {
			load.Bookings++
			load.BookedHour += booking.EndHour - booking.StartHour
		}
		load.Waitlisted = len(s.schedule.Waitlist(stage.ID))
		out = append(out, load)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StageID < out[j].StageID })
	return out
}

// ShootDayReadiness reports whether a shooting day can go ahead.
type ShootDayReadiness struct {
	ShootDayID string   `json:"shoot_day_id"`
	Date       string   `json:"date"`
	Scenes     int      `json:"scenes"`
	Pages      int      `json:"pages"`
	Ready      bool     `json:"ready"`
	Blockers   []string `json:"blockers"`
}

// Readiness reports whether every scene of a shooting day can be shot.
func (s *Service) Readiness(shootDayID string) (ShootDayReadiness, error) {
	day, err := s.store.ShootDay(shootDayID)
	if err != nil {
		return ShootDayReadiness{}, fmt.Errorf("readiness of %s: %w", shootDayID, err)
	}
	readiness := ShootDayReadiness{
		ShootDayID: day.ID,
		Date:       day.Date,
		Scenes:     len(day.Scenes),
		Pages:      day.TotalPages(),
		Blockers:   []string{},
	}
	for _, scene := range day.Scenes {
		if err := s.construction.EnsureReady(scene.StructureID); err != nil {
			readiness.Blockers = append(readiness.Blockers,
				fmt.Sprintf("scene %s: %s", scene.Number, err.Error()))
		}
	}
	readiness.Ready = len(readiness.Blockers) == 0
	return readiness, nil
}

// ErrNoProduction is returned when a report is requested without a picture.
var ErrNoProduction = fmt.Errorf("production_id is required: %w", errs.ErrInvalid)
