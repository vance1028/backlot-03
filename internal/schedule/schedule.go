// Package schedule books the sound stages of the film base.
//
// A request that collides with an existing booking is not rejected outright: it
// goes on the waitlist of that stage and day, so the production office can pick
// it up when the slot frees.
package schedule

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"backlot/internal/errs"
	"backlot/internal/model"
	"backlot/internal/store"
)

// IsConflict reports whether err describes a booking collision.
//
// Every layer between the collision and this call wraps the error with its own
// context, so the check has to look at the wrapped sentinel rather than at the
// message.
func IsConflict(err error) bool {
	return errors.Is(err, errs.ErrConflict)
}

// Clock returns the current time; tests inject a fixed clock.
type Clock func() time.Time

// Service books stages and keeps the waitlist.
type Service struct {
	store *store.Store
	now   Clock
}

// New builds a schedule service. A nil clock falls back to time.Now.
func New(st *store.Store, now Clock) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: st, now: now}
}

// BookRequest is the payload accepted by Book and Reserve.
type BookRequest struct {
	StageID      string `json:"stage_id"`
	ProductionID string `json:"production_id"`
	Date         string `json:"date"`
	StartHour    int    `json:"start_hour"`
	EndHour      int    `json:"end_hour"`
	Crew         string `json:"crew,omitempty"`
}

// Book grants a stage slot, or reports a collision.
func (s *Service) Book(req BookRequest) (*model.Booking, error) {
	stage, err := s.validate(req)
	if err != nil {
		return nil, err
	}

	candidate := model.Booking{
		StageID:   stage.ID,
		Date:      req.Date,
		StartHour: req.StartHour,
		EndHour:   req.EndHour,
	}
	if clash := s.firstClash(candidate); clash != nil {
		return nil, fmt.Errorf("book stage %s on %s %02d:00-%02d:00: taken by %s: %w",
			stage.ID, req.Date, req.StartHour, req.EndHour, clash.ID, errs.ErrConflict)
	}

	booking := &model.Booking{
		ID:           s.store.NextBookingID(),
		StageID:      stage.ID,
		ProductionID: req.ProductionID,
		Date:         req.Date,
		StartHour:    req.StartHour,
		EndHour:      req.EndHour,
		Crew:         strings.TrimSpace(req.Crew),
	}
	if err := s.store.CreateBooking(booking); err != nil {
		return nil, fmt.Errorf("book stage %s: %w", stage.ID, err)
	}
	return booking.Clone(), nil
}

// Outcome tells a granted booking apart from a waitlisted request.
type Outcome string

// Reserve outcomes.
const (
	OutcomeBooked     Outcome = "booked"
	OutcomeWaitlisted Outcome = "waitlisted"
)

// Reservation is the result of Reserve.
type Reservation struct {
	Outcome  Outcome              `json:"outcome"`
	Booking  *model.Booking       `json:"booking,omitempty"`
	Waitlist *model.WaitlistEntry `json:"waitlist,omitempty"`
}

// Reserve grants a stage slot, and puts the request on the waitlist when the
// slot is already taken.
//
// Only a collision leads to the waitlist; every other failure is reported to the
// caller unchanged.
func (s *Service) Reserve(req BookRequest) (Reservation, error) {
	booking, err := s.Book(req)
	if err == nil {
		return Reservation{Outcome: OutcomeBooked, Booking: booking}, nil
	}
	if !IsConflict(err) {
		return Reservation{}, err
	}

	candidate := model.Booking{
		StageID:   req.StageID,
		Date:      req.Date,
		StartHour: req.StartHour,
		EndHour:   req.EndHour,
	}
	blockedBy := ""
	if clash := s.firstClash(candidate); clash != nil {
		blockedBy = clash.ID
	}
	entry := &model.WaitlistEntry{
		ID:           s.store.NextWaitlistID(),
		StageID:      req.StageID,
		ProductionID: req.ProductionID,
		Date:         req.Date,
		StartHour:    req.StartHour,
		EndHour:      req.EndHour,
		Crew:         strings.TrimSpace(req.Crew),
		BlockedBy:    blockedBy,
		CreatedAt:    s.now(),
	}
	if appendErr := s.store.AppendWaitlist(entry); appendErr != nil {
		return Reservation{}, fmt.Errorf("waitlist stage %s: %w", req.StageID, appendErr)
	}
	return Reservation{Outcome: OutcomeWaitlisted, Waitlist: entry}, nil
}

// Cancel releases a granted booking.
func (s *Service) Cancel(bookingID string) error {
	if err := s.store.DeleteBooking(bookingID); err != nil {
		return fmt.Errorf("cancel booking %s: %w", bookingID, err)
	}
	return nil
}

// Bookings lists the bookings of a stage, or of every stage when stageID is
// empty.
func (s *Service) Bookings(stageID string) []*model.Booking {
	return s.store.ListBookings(stageID)
}

// Waitlist lists the waitlist of a stage, or the whole waitlist when stageID is
// empty.
func (s *Service) Waitlist(stageID string) []*model.WaitlistEntry {
	return s.store.ListWaitlist(stageID)
}

// BulkResult is the outcome of a bulk reservation.
type BulkResult struct {
	Requested   int      `json:"requested"`
	Booked      int      `json:"booked"`
	Waitlisted  int      `json:"waitlisted"`
	Rejected    int      `json:"rejected"`
	BookingIDs  []string `json:"booking_ids"`
	WaitlistIDs []string `json:"waitlist_ids"`
	Errors      []string `json:"errors,omitempty"`
}

// ReserveBulk runs Reserve over a list of requests and reports the tally.
func (s *Service) ReserveBulk(requests []BookRequest) BulkResult {
	result := BulkResult{BookingIDs: []string{}, WaitlistIDs: []string{}}
	for _, req := range requests {
		result.Requested++
		reservation, err := s.Reserve(req)
		if err != nil {
			result.Rejected++
			result.Errors = append(result.Errors, err.Error())
			continue
		}
		switch reservation.Outcome {
		case OutcomeBooked:
			result.Booked++
			result.BookingIDs = append(result.BookingIDs, reservation.Booking.ID)
		case OutcomeWaitlisted:
			result.Waitlisted++
			result.WaitlistIDs = append(result.WaitlistIDs, reservation.Waitlist.ID)
		}
	}
	return result
}

// validate checks a booking request and returns the stage it targets.
func (s *Service) validate(req BookRequest) (model.Stage, error) {
	stage, err := s.store.Stage(req.StageID)
	if err != nil {
		return model.Stage{}, fmt.Errorf("book stage %s: %w", req.StageID, err)
	}
	if _, err := s.store.Production(req.ProductionID); err != nil {
		return model.Stage{}, fmt.Errorf("book stage %s: production %s: %w", req.StageID, req.ProductionID, err)
	}
	if _, err := model.ParseDate(req.Date); err != nil {
		return model.Stage{}, fmt.Errorf("book stage %s: date %q: %w", req.StageID, req.Date, errs.ErrInvalid)
	}
	if req.EndHour <= req.StartHour {
		return model.Stage{}, fmt.Errorf("book stage %s: %02d:00-%02d:00 is not a window: %w",
			req.StageID, req.StartHour, req.EndHour, errs.ErrInvalid)
	}
	if req.StartHour < stage.OpenHour || req.EndHour > stage.ShutHour {
		return model.Stage{}, fmt.Errorf("book stage %s: %02d:00-%02d:00 is outside the stage hours %02d:00-%02d:00: %w",
			req.StageID, req.StartHour, req.EndHour, stage.OpenHour, stage.ShutHour, errs.ErrInvalid)
	}
	return stage, nil
}

// firstClash returns the first stored booking that overlaps the candidate.
func (s *Service) firstClash(candidate model.Booking) *model.Booking {
	for _, existing := range s.store.ListBookings(candidate.StageID) {
		if existing.Overlaps(candidate) {
			return existing
		}
	}
	return nil
}
