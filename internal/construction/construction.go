// Package construction tracks the practical sets that are built on the lot and
// the acceptance inspection of every structure.
package construction

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"backlot/internal/errs"
	"backlot/internal/model"
	"backlot/internal/store"
)

// Clock returns the current time; tests inject a fixed clock.
type Clock func() time.Time

// Service implements the construction and acceptance use cases.
type Service struct {
	store *store.Store
	now   Clock
}

// New builds a construction service. A nil clock falls back to time.Now.
func New(st *store.Store, now Clock) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: st, now: now}
}

// AddRequest is the payload accepted by Add.
type AddRequest struct {
	ZoneID  string `json:"zone_id"`
	Name    string `json:"name"`
	Kind    string `json:"kind,omitempty"`
	AreaSqm int    `json:"area_sqm"`
	Floors  int    `json:"floors"`
}

// Add registers a planned structure in a zone.
func (s *Service) Add(req AddRequest) (*model.SetStructure, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, fmt.Errorf("add structure: name is required: %w", errs.ErrInvalid)
	}
	if req.AreaSqm <= 0 {
		return nil, fmt.Errorf("add structure %s: area_sqm must be positive: %w", name, errs.ErrInvalid)
	}
	floors := req.Floors
	if floors <= 0 {
		floors = 1
	}
	if _, err := s.store.Zone(req.ZoneID); err != nil {
		return nil, fmt.Errorf("add structure %s: zone %s: %w", name, req.ZoneID, err)
	}

	structure := &model.SetStructure{
		ID:      s.store.NextStructureID(),
		ZoneID:  req.ZoneID,
		Name:    name,
		Kind:    strings.TrimSpace(req.Kind),
		AreaSqm: req.AreaSqm,
		Floors:  floors,
		Status:  model.StatusPlanned,
	}
	if err := s.store.PutStructure(structure); err != nil {
		return nil, err
	}
	return structure.Clone(), nil
}

// Get returns one structure.
func (s *Service) Get(id string) (*model.SetStructure, error) {
	structure, err := s.store.Structure(id)
	if err != nil {
		return nil, fmt.Errorf("structure %s: %w", id, err)
	}
	return structure, nil
}

// List returns the structures of a zone, or of every zone when zoneID is empty.
func (s *Service) List(zoneID string) []*model.SetStructure {
	return s.store.ListStructures(zoneID)
}

// allowedTransitions is the construction state machine.
var allowedTransitions = map[model.BuildStatus][]model.BuildStatus{
	model.StatusPlanned:   {model.StatusBuilding},
	model.StatusBuilding:  {model.StatusInspected},
	model.StatusInspected: {model.StatusBuilding, model.StatusStruck},
	model.StatusStruck:    {},
}

// CanTransition reports whether the state machine allows from -> to.
func CanTransition(from, to model.BuildStatus) bool {
	for _, candidate := range allowedTransitions[from] {
		if candidate == to {
			return true
		}
	}
	return false
}

// Advance moves a structure to the next construction state.
func (s *Service) Advance(id string, next model.BuildStatus) (*model.SetStructure, error) {
	if !model.ValidBuildStatus(next) {
		return nil, fmt.Errorf("advance structure %s: unknown status %q: %w", id, next, errs.ErrInvalid)
	}
	if next == model.StatusInspected {
		return nil, fmt.Errorf("advance structure %s: use the inspection endpoint: %w", id, errs.ErrInvalid)
	}
	var out *model.SetStructure
	err := s.store.UpdateStructure(id, func(structure *model.SetStructure) error {
		if !CanTransition(structure.Status, next) {
			return fmt.Errorf("advance structure %s from %s to %s: %w",
				id, structure.Status, next, errs.ErrIllegalTransition)
		}
		structure.Status = next
		if next == model.StatusBuilding {
			structure.Acceptance = nil
		}
		out = structure.Clone()
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("advance structure %s: %w", id, err)
	}
	return out, nil
}

// InspectRequest is the payload accepted by Inspect.
type InspectRequest struct {
	Inspector string   `json:"inspector"`
	Passed    bool     `json:"passed"`
	Findings  []string `json:"findings,omitempty"`
}

// Inspect records the acceptance inspection of a structure.
func (s *Service) Inspect(id string, req InspectRequest) (*model.SetStructure, error) {
	inspector := strings.TrimSpace(req.Inspector)
	if inspector == "" {
		return nil, fmt.Errorf("inspect structure %s: inspector is required: %w", id, errs.ErrInvalid)
	}
	if !req.Passed && len(req.Findings) == 0 {
		return nil, fmt.Errorf("inspect structure %s: a failed inspection needs findings: %w", id, errs.ErrInvalid)
	}

	var out *model.SetStructure
	err := s.store.UpdateStructure(id, func(structure *model.SetStructure) error {
		if structure.Status != model.StatusBuilding && structure.Status != model.StatusInspected {
			return fmt.Errorf("inspect structure %s in status %s: %w", id, structure.Status, errs.ErrIllegalTransition)
		}
		findings := make([]string, len(req.Findings))
		copy(findings, req.Findings)
		structure.Acceptance = &model.Acceptance{
			Inspector: inspector,
			Date:      model.FormatDate(s.now()),
			Passed:    req.Passed,
			Findings:  findings,
		}
		structure.Status = model.StatusInspected
		out = structure.Clone()
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("inspect structure %s: %w", id, err)
	}
	return out, nil
}

// Progress is the build progress of one zone.
type Progress struct {
	ZoneID string `json:"zone_id"`
	Name   string `json:"name"`

	PlannedStructures int `json:"planned_structures"`
	PlannedAreaSqm    int `json:"planned_area_sqm"`

	// Structures counts every registered structure of the zone.
	Structures int `json:"structures"`
	// BuiltAreaSqm is the area of every registered structure.
	BuiltAreaSqm int `json:"built_area_sqm"`

	// InspectedStructures counts the structures that have an acceptance record,
	// whether they passed or not.
	InspectedStructures int `json:"inspected_structures"`
	// AcceptedStructures counts the structures that passed acceptance.
	AcceptedStructures int `json:"accepted_structures"`
	// AcceptedAreaSqm is the area that passed acceptance.
	AcceptedAreaSqm int `json:"accepted_area_sqm"`
	// PendingStructures counts the structures that have not been inspected yet.
	PendingStructures int `json:"pending_structures"`

	ByStatus map[string]int `json:"by_status"`
	// AcceptedAreaPercent is the accepted area as a percentage of the planned
	// area, rounded down.
	AcceptedAreaPercent int `json:"accepted_area_percent"`
}

// Progress reports the build progress of one zone.
func (s *Service) Progress(zoneID string) (Progress, error) {
	zone, err := s.store.Zone(zoneID)
	if err != nil {
		return Progress{}, fmt.Errorf("progress of zone %s: %w", zoneID, err)
	}
	structures := s.store.ListStructures(zoneID)

	progress := Progress{
		ZoneID:            zone.ID,
		Name:              zone.Name,
		PlannedStructures: zone.PlannedStructures,
		PlannedAreaSqm:    zone.PlannedAreaSqm,
		ByStatus:          map[string]int{},
	}
	for _, structure := range structures {
		progress.Structures++
		progress.BuiltAreaSqm += structure.AreaSqm
		progress.ByStatus[string(structure.Status)]++
		if structure.Inspected() {
			progress.InspectedStructures++
		} else {
			progress.PendingStructures++
		}
	}

	accepted, acceptedArea := acceptedTally(structures)
	progress.AcceptedStructures = accepted
	progress.AcceptedAreaSqm = acceptedArea
	if progress.PlannedAreaSqm > 0 {
		progress.AcceptedAreaPercent = progress.AcceptedAreaSqm * 100 / progress.PlannedAreaSqm
	}
	return progress, nil
}

// acceptedTally counts the structures that passed acceptance and the area they
// cover.
//
// Structures that have not been inspected yet carry no acceptance record and
// must be counted as not accepted.
func acceptedTally(structures []*model.SetStructure) (count int, areaSqm int) {
	for _, structure := range structures {
		if structure.Accepted() {
			count++
			areaSqm += structure.AreaSqm
		}
	}
	return count, areaSqm
}

// ZoneProgress reports the build progress of every zone, ordered by identifier.
func (s *Service) ZoneProgress() ([]Progress, error) {
	zones := s.store.ListZones()
	out := make([]Progress, 0, len(zones))
	for _, zone := range zones {
		progress, err := s.Progress(zone.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, progress)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ZoneID < out[j].ZoneID })
	return out, nil
}

// ReadyForShooting reports the structures of a zone that passed acceptance and
// can therefore be shot on.
func (s *Service) ReadyForShooting(zoneID string) ([]*model.SetStructure, error) {
	if _, err := s.store.Zone(zoneID); err != nil {
		return nil, fmt.Errorf("ready structures of zone %s: %w", zoneID, err)
	}
	out := make([]*model.SetStructure, 0)
	for _, structure := range s.store.ListStructures(zoneID) {
		if structure.Accepted() {
			out = append(out, structure)
		}
	}
	return out, nil
}

// EnsureReady reports whether a structure may be used for shooting.
func (s *Service) EnsureReady(structureID string) error {
	structure, err := s.store.Structure(structureID)
	if err != nil {
		return fmt.Errorf("ensure structure %s: %w", structureID, err)
	}
	if !structure.Accepted() {
		return fmt.Errorf("structure %s has not passed acceptance: %w", structureID, errs.ErrNotReady)
	}
	return nil
}
