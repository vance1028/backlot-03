package schedule_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"backlot/internal/errs"
	"backlot/internal/model"
	"backlot/internal/schedule"
	"backlot/internal/store"
)

var bookingNow = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

func newSchedule(t *testing.T) *schedule.Service {
	t.Helper()
	st := store.New()
	if err := st.PutStage(model.Stage{ID: "S-01", Name: "1 号摄影棚", AreaSqm: 5_000, OpenHour: 8, ShutHour: 22}); err != nil {
		t.Fatalf("put stage: %v", err)
	}
	if err := st.PutStage(model.Stage{ID: "S-02", Name: "2 号摄影棚", AreaSqm: 3_200, OpenHour: 8, ShutHour: 20}); err != nil {
		t.Fatalf("put stage: %v", err)
	}
	if err := st.PutProduction(model.Production{ID: "P-DRAGON", Title: "欢迎来龙餐馆"}); err != nil {
		t.Fatalf("put production: %v", err)
	}
	if err := st.PutProduction(model.Production{ID: "P-HARBOR", Title: "港湾来信"}); err != nil {
		t.Fatalf("put production: %v", err)
	}
	return schedule.New(st, func() time.Time { return bookingNow })
}

func request(stage, production string, start, end int) schedule.BookRequest {
	return schedule.BookRequest{
		StageID:      stage,
		ProductionID: production,
		Date:         "2026-03-10",
		StartHour:    start,
		EndHour:      end,
		Crew:         production + " 组",
	}
}

// TestIsConflictRecognisesAnAnnotatedCollision checks the classifier the booking
// flow relies on: the collision is reported through several layers, each of which
// adds its own context to the error.
func TestIsConflictRecognisesAnAnnotatedCollision(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"bare sentinel", errs.ErrConflict, true},
		{"annotated once", fmt.Errorf("book stage S-01: %w", errs.ErrConflict), true},
		{
			"annotated twice",
			fmt.Errorf("reserve: %w", fmt.Errorf("book stage S-01 on 2026-03-10: %w", errs.ErrConflict)),
			true,
		},
		{"another sentinel", fmt.Errorf("book stage S-01: %w", errs.ErrNotFound), false},
		{"unrelated error", errors.New("record conflict happened somewhere"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := schedule.IsConflict(tc.err); got != tc.want {
				t.Fatalf("IsConflict(%v) = %t, want %t", tc.err, got, tc.want)
			}
		})
	}
}

// TestReserveWaitlistsACollidingRequest checks the reservation flow: a request
// that collides with a granted booking goes on the waitlist of that stage and
// day instead of being turned away.
func TestReserveWaitlistsACollidingRequest(t *testing.T) {
	svc := newSchedule(t)

	first, err := svc.Reserve(request("S-01", "P-DRAGON", 9, 12))
	if err != nil {
		t.Fatalf("first reservation: %v", err)
	}
	if first.Outcome != schedule.OutcomeBooked || first.Booking == nil {
		t.Fatalf("first reservation = %+v, want a granted booking", first)
	}

	second, err := svc.Reserve(request("S-01", "P-HARBOR", 10, 13))
	if err != nil {
		t.Fatalf("colliding reservation: %v", err)
	}
	if second.Outcome != schedule.OutcomeWaitlisted {
		t.Fatalf("colliding reservation outcome = %q, want waitlisted", second.Outcome)
	}
	if second.Waitlist == nil {
		t.Fatal("colliding reservation has no waitlist entry")
	}
	if second.Waitlist.Position != 1 {
		t.Fatalf("waitlist position = %d, want 1", second.Waitlist.Position)
	}
	if second.Waitlist.BlockedBy != first.Booking.ID {
		t.Fatalf("blocked by %q, want %q", second.Waitlist.BlockedBy, first.Booking.ID)
	}

	third, err := svc.Reserve(request("S-01", "P-HARBOR", 11, 14))
	if err != nil {
		t.Fatalf("second colliding reservation: %v", err)
	}
	if third.Outcome != schedule.OutcomeWaitlisted || third.Waitlist.Position != 2 {
		t.Fatalf("second colliding reservation = %+v, want waitlist position 2", third)
	}

	if got := len(svc.Waitlist("S-01")); got != 2 {
		t.Fatalf("waitlist = %d entries, want 2", got)
	}
	if got := len(svc.Bookings("S-01")); got != 1 {
		t.Fatalf("bookings = %d, want 1", got)
	}
}

// TestReserveGrantsANonCollidingRequest checks that back to back windows are not
// treated as a collision.
func TestReserveGrantsANonCollidingRequest(t *testing.T) {
	svc := newSchedule(t)

	if _, err := svc.Reserve(request("S-01", "P-DRAGON", 9, 12)); err != nil {
		t.Fatalf("first reservation: %v", err)
	}
	back, err := svc.Reserve(request("S-01", "P-HARBOR", 12, 15))
	if err != nil {
		t.Fatalf("back to back reservation: %v", err)
	}
	if back.Outcome != schedule.OutcomeBooked {
		t.Fatalf("back to back reservation outcome = %q, want booked", back.Outcome)
	}

	other, err := svc.Reserve(request("S-02", "P-HARBOR", 10, 13))
	if err != nil {
		t.Fatalf("other stage reservation: %v", err)
	}
	if other.Outcome != schedule.OutcomeBooked {
		t.Fatalf("other stage reservation outcome = %q, want booked", other.Outcome)
	}
	if got := len(svc.Waitlist("")); got != 0 {
		t.Fatalf("waitlist = %d entries, want none", got)
	}
}

// TestReserveDoesNotWaitlistOtherFailures checks that only a collision leads to
// the waitlist.
func TestReserveDoesNotWaitlistOtherFailures(t *testing.T) {
	svc := newSchedule(t)

	cases := []struct {
		name    string
		request schedule.BookRequest
		wantIs  error
	}{
		{"unknown stage", request("S-99", "P-DRAGON", 9, 12), errs.ErrNotFound},
		{"unknown production", request("S-01", "P-NOPE", 9, 12), errs.ErrNotFound},
		{"outside the stage hours", request("S-01", "P-DRAGON", 6, 9), errs.ErrInvalid},
		{"empty window", request("S-01", "P-DRAGON", 10, 10), errs.ErrInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.Reserve(tc.request); !errors.Is(err, tc.wantIs) {
				t.Fatalf("err = %v, want %v", err, tc.wantIs)
			}
		})
	}
	if got := len(svc.Waitlist("")); got != 0 {
		t.Fatalf("waitlist = %d entries, want none", got)
	}
}

// TestReserveBulkTellsCollisionsApartFromRejections checks the tally of a bulk
// reservation.
func TestReserveBulkTellsCollisionsApartFromRejections(t *testing.T) {
	svc := newSchedule(t)

	result := svc.ReserveBulk([]schedule.BookRequest{
		request("S-01", "P-DRAGON", 9, 12),  // booked
		request("S-01", "P-HARBOR", 10, 13), // collides -> waitlisted
		request("S-01", "P-HARBOR", 11, 12), // collides -> waitlisted
		request("S-02", "P-DRAGON", 9, 12),  // booked
		request("S-99", "P-DRAGON", 9, 12),  // unknown stage -> rejected
		request("S-01", "P-DRAGON", 6, 7),   // outside the hours -> rejected
	})

	if result.Requested != 6 {
		t.Fatalf("requested = %d, want 6", result.Requested)
	}
	if result.Booked != 2 {
		t.Errorf("booked = %d, want 2", result.Booked)
	}
	if result.Waitlisted != 2 {
		t.Errorf("waitlisted = %d, want 2", result.Waitlisted)
	}
	if result.Rejected != 2 {
		t.Errorf("rejected = %d, want 2", result.Rejected)
	}
	if len(result.BookingIDs) != 2 || len(result.WaitlistIDs) != 2 {
		t.Fatalf("result = %+v, want two bookings and two waitlist entries", result)
	}
	if len(result.Errors) != 2 {
		t.Fatalf("errors = %v, want 2", result.Errors)
	}
}

// TestBookReportsACollisionWithoutWaitlisting checks that the plain booking call
// still reports a collision to the caller.
func TestBookReportsACollisionWithoutWaitlisting(t *testing.T) {
	svc := newSchedule(t)

	if _, err := svc.Book(request("S-01", "P-DRAGON", 9, 12)); err != nil {
		t.Fatalf("first booking: %v", err)
	}
	_, err := svc.Book(request("S-01", "P-HARBOR", 10, 13))
	if !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("colliding booking: err = %v, want a conflict", err)
	}
	if !schedule.IsConflict(err) {
		t.Fatalf("IsConflict(%v) = false, want true", err)
	}
	if got := len(svc.Waitlist("")); got != 0 {
		t.Fatalf("Book must not touch the waitlist, got %d entries", got)
	}
}
