// Package store is the in-memory persistence layer of backlot.
//
// Reads hand out clones so callers cannot mutate stored records by accident;
// writes go through the Update helpers, which apply a mutator while the store
// lock is held.
package store

import (
	"fmt"
	"sort"
	"sync"

	"backlot/internal/errs"
	"backlot/internal/model"
)

// Store keeps every backlot record in memory.
type Store struct {
	mu           sync.RWMutex
	productions  map[string]model.Production
	zones        map[string]model.Zone
	structures   map[string]*model.SetStructure
	stages       map[string]model.Stage
	bookings     map[string]*model.Booking
	waitlist     []*model.WaitlistEntry
	shootDays    map[string]*model.ShootDay
	boxOffice    []model.BoxOfficeEntry
	bookingSeq   int
	waitlistSeq  int
	structureSeq int
}

// New returns an empty store.
func New() *Store {
	return &Store{
		productions: map[string]model.Production{},
		zones:       map[string]model.Zone{},
		structures:  map[string]*model.SetStructure{},
		stages:      map[string]model.Stage{},
		bookings:    map[string]*model.Booking{},
		waitlist:    []*model.WaitlistEntry{},
		shootDays:   map[string]*model.ShootDay{},
		boxOffice:   []model.BoxOfficeEntry{},
	}
}

// NextBookingID hands out the next sequential booking number.
func (s *Store) NextBookingID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bookingSeq++
	return fmt.Sprintf("BK-%05d", s.bookingSeq)
}

// NextWaitlistID hands out the next sequential waitlist number.
func (s *Store) NextWaitlistID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waitlistSeq++
	return fmt.Sprintf("WL-%05d", s.waitlistSeq)
}

// NextStructureID hands out the next sequential structure number.
func (s *Store) NextStructureID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.structureSeq++
	return fmt.Sprintf("ST-%05d", s.structureSeq)
}

// PutProduction stores a picture.
func (s *Store) PutProduction(production model.Production) error {
	if production.ID == "" {
		return fmt.Errorf("put production: id is required: %w", errs.ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.productions[production.ID] = production
	return nil
}

// Production returns one picture.
func (s *Store) Production(id string) (model.Production, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	production, ok := s.productions[id]
	if !ok {
		return model.Production{}, errs.ErrNotFound
	}
	return production, nil
}

// ListProductions returns every picture sorted by identifier.
func (s *Store) ListProductions() []model.Production {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Production, 0, len(s.productions))
	for _, production := range s.productions {
		out = append(out, production)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// PutZone stores a zone.
func (s *Store) PutZone(zone model.Zone) error {
	if zone.ID == "" {
		return fmt.Errorf("put zone: id is required: %w", errs.ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.zones[zone.ID] = zone
	return nil
}

// Zone returns one zone.
func (s *Store) Zone(id string) (model.Zone, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	zone, ok := s.zones[id]
	if !ok {
		return model.Zone{}, errs.ErrNotFound
	}
	return zone, nil
}

// ListZones returns every zone sorted by identifier.
func (s *Store) ListZones() []model.Zone {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Zone, 0, len(s.zones))
	for _, zone := range s.zones {
		out = append(out, zone)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// PutStructure stores one structure of a practical set.
func (s *Store) PutStructure(structure *model.SetStructure) error {
	if structure == nil || structure.ID == "" {
		return fmt.Errorf("put structure: id is required: %w", errs.ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.structures[structure.ID] = structure.Clone()
	return nil
}

// Structure returns a clone of one structure.
func (s *Store) Structure(id string) (*model.SetStructure, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	structure, ok := s.structures[id]
	if !ok {
		return nil, errs.ErrNotFound
	}
	return structure.Clone(), nil
}

// UpdateStructure applies mutate to one structure under the write lock.
func (s *Store) UpdateStructure(id string, mutate func(*model.SetStructure) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	structure, ok := s.structures[id]
	if !ok {
		return errs.ErrNotFound
	}
	return mutate(structure)
}

// ListStructures returns the structures of a zone, or of every zone when zoneID
// is empty, sorted by identifier.
func (s *Store) ListStructures(zoneID string) []*model.SetStructure {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*model.SetStructure, 0, len(s.structures))
	for _, structure := range s.structures {
		if zoneID != "" && structure.ZoneID != zoneID {
			continue
		}
		out = append(out, structure.Clone())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// PutStage stores a sound stage.
func (s *Store) PutStage(stage model.Stage) error {
	if stage.ID == "" {
		return fmt.Errorf("put stage: id is required: %w", errs.ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stages[stage.ID] = stage
	return nil
}

// Stage returns one sound stage.
func (s *Store) Stage(id string) (model.Stage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	stage, ok := s.stages[id]
	if !ok {
		return model.Stage{}, errs.ErrNotFound
	}
	return stage, nil
}

// ListStages returns every sound stage sorted by identifier.
func (s *Store) ListStages() []model.Stage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Stage, 0, len(s.stages))
	for _, stage := range s.stages {
		out = append(out, stage)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// CreateBooking stores a new booking.
func (s *Store) CreateBooking(booking *model.Booking) error {
	if booking == nil || booking.ID == "" {
		return fmt.Errorf("create booking: id is required: %w", errs.ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.bookings[booking.ID]; ok {
		return errs.ErrConflict
	}
	s.bookings[booking.ID] = booking.Clone()
	return nil
}

// Booking returns a clone of one booking.
func (s *Store) Booking(id string) (*model.Booking, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	booking, ok := s.bookings[id]
	if !ok {
		return nil, errs.ErrNotFound
	}
	return booking.Clone(), nil
}

// DeleteBooking removes a booking.
func (s *Store) DeleteBooking(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.bookings[id]; !ok {
		return errs.ErrNotFound
	}
	delete(s.bookings, id)
	return nil
}

// ListBookings returns the bookings of a stage, or of every stage when stageID
// is empty, sorted by date and start hour.
func (s *Store) ListBookings(stageID string) []*model.Booking {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*model.Booking, 0, len(s.bookings))
	for _, booking := range s.bookings {
		if stageID != "" && booking.StageID != stageID {
			continue
		}
		out = append(out, booking.Clone())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		if out[i].StartHour != out[j].StartHour {
			return out[i].StartHour < out[j].StartHour
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// AppendWaitlist stores a waitlist entry and returns its position.
func (s *Store) AppendWaitlist(entry *model.WaitlistEntry) error {
	if entry == nil || entry.ID == "" {
		return fmt.Errorf("append waitlist: id is required: %w", errs.ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	position := 1
	for _, existing := range s.waitlist {
		if existing.StageID == entry.StageID && existing.Date == entry.Date {
			position++
		}
	}
	stored := entry.Clone()
	stored.Position = position
	s.waitlist = append(s.waitlist, stored)
	entry.Position = position
	return nil
}

// ListWaitlist returns the waitlist of a stage, or the whole waitlist when
// stageID is empty, in insertion order.
func (s *Store) ListWaitlist(stageID string) []*model.WaitlistEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*model.WaitlistEntry, 0, len(s.waitlist))
	for _, entry := range s.waitlist {
		if stageID != "" && entry.StageID != stageID {
			continue
		}
		out = append(out, entry.Clone())
	}
	return out
}

// PutShootDay stores a call sheet.
func (s *Store) PutShootDay(day *model.ShootDay) error {
	if day == nil || day.ID == "" {
		return fmt.Errorf("put shoot day: id is required: %w", errs.ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shootDays[day.ID] = day.Clone()
	return nil
}

// ShootDay returns a clone of one call sheet.
func (s *Store) ShootDay(id string) (*model.ShootDay, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	day, ok := s.shootDays[id]
	if !ok {
		return nil, errs.ErrNotFound
	}
	return day.Clone(), nil
}

// ListShootDays returns the call sheets of a production, or of every production
// when productionID is empty, sorted by date.
func (s *Store) ListShootDays(productionID string) []*model.ShootDay {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*model.ShootDay, 0, len(s.shootDays))
	for _, day := range s.shootDays {
		if productionID != "" && day.ProductionID != productionID {
			continue
		}
		out = append(out, day.Clone())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// AppendBoxOffice stores one box office day.
func (s *Store) AppendBoxOffice(entry model.BoxOfficeEntry) error {
	if entry.ProductionID == "" || entry.Date == "" {
		return fmt.Errorf("append box office: production_id and date are required: %w", errs.ErrInvalid)
	}
	if _, err := model.ParseDate(entry.Date); err != nil {
		return fmt.Errorf("append box office: date %q: %w", entry.Date, errs.ErrInvalid)
	}
	if entry.Kind == "" {
		entry.Kind = model.ReleaseRegular
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.boxOffice = append(s.boxOffice, entry)
	return nil
}

// ListBoxOffice returns the box office days of a picture, or of every picture
// when productionID is empty, ordered by date.
func (s *Store) ListBoxOffice(productionID string) []model.BoxOfficeEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.BoxOfficeEntry, 0, len(s.boxOffice))
	for _, entry := range s.boxOffice {
		if productionID != "" && entry.ProductionID != productionID {
			continue
		}
		out = append(out, entry)
	}
	model.SortEntriesByDate(out)
	return out
}
