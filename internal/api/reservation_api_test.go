package api_test

import (
	"net/http"
	"testing"
)

// reservationBody is the decoded shape of a reservation response.
type reservationBody struct {
	Outcome string `json:"outcome"`
	Booking *struct {
		ID string `json:"id"`
	} `json:"booking"`
	Waitlist *struct {
		ID        string `json:"id"`
		Position  int    `json:"position"`
		BlockedBy string `json:"blocked_by"`
	} `json:"waitlist"`
}

func reservationPayload(stage, production string, start, end int) map[string]any {
	return map[string]any{
		"stage_id":      stage,
		"production_id": production,
		"date":          "2026-03-10",
		"start_hour":    start,
		"end_hour":      end,
	}
}

// TestReservationEndpointWaitlistsACollidingRequest checks the reservation
// endpoint: a slot that is already taken puts the request on the waitlist and is
// reported with 202 instead of being turned away.
func TestReservationEndpointWaitlistsACollidingRequest(t *testing.T) {
	env := newEnv(t)

	rec := env.do(http.MethodPost, "/api/reservations", reservationPayload("S-01", "P-DRAGON", 9, 12))
	env.expectStatus(rec, http.StatusCreated, "first reservation")
	var first reservationBody
	env.decodeBody(rec, &first)
	if first.Outcome != "booked" || first.Booking == nil {
		t.Fatalf("first reservation = %+v, want a granted booking", first)
	}

	rec = env.do(http.MethodPost, "/api/reservations", reservationPayload("S-01", "P-HARBOR", 10, 13))
	env.expectStatus(rec, http.StatusAccepted, "colliding reservation")
	var second reservationBody
	env.decodeBody(rec, &second)
	if second.Outcome != "waitlisted" || second.Waitlist == nil {
		t.Fatalf("colliding reservation = %+v, want a waitlist entry", second)
	}
	if second.Waitlist.Position != 1 {
		t.Fatalf("waitlist position = %d, want 1", second.Waitlist.Position)
	}
	if second.Waitlist.BlockedBy != first.Booking.ID {
		t.Fatalf("blocked by %q, want %q", second.Waitlist.BlockedBy, first.Booking.ID)
	}

	rec = env.do(http.MethodGet, "/api/stages/S-01/waitlist", nil)
	env.expectStatus(rec, http.StatusOK, "waitlist")
	var waitlist struct {
		Count int `json:"count"`
	}
	env.decodeBody(rec, &waitlist)
	if waitlist.Count != 1 {
		t.Fatalf("waitlist = %d entries, want 1", waitlist.Count)
	}

	rec = env.do(http.MethodGet, "/api/stages/S-01/bookings", nil)
	env.expectStatus(rec, http.StatusOK, "bookings")
	var bookings struct {
		Count int `json:"count"`
	}
	env.decodeBody(rec, &bookings)
	if bookings.Count != 1 {
		t.Fatalf("bookings = %d, want 1", bookings.Count)
	}
}

// TestReservationEndpointRejectsOtherFailures checks that only a collision leads
// to the waitlist.
func TestReservationEndpointRejectsOtherFailures(t *testing.T) {
	env := newEnv(t)

	cases := []struct {
		name    string
		payload map[string]any
		want    int
	}{
		{"unknown stage", reservationPayload("S-99", "P-DRAGON", 9, 12), http.StatusNotFound},
		{"unknown production", reservationPayload("S-01", "P-NOPE", 9, 12), http.StatusNotFound},
		{"outside the stage hours", reservationPayload("S-01", "P-DRAGON", 5, 7), http.StatusBadRequest},
		{"empty window", reservationPayload("S-01", "P-DRAGON", 10, 10), http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := env.with(t)
			rec := env.do(http.MethodPost, "/api/reservations", tc.payload)
			env.expectStatus(rec, tc.want, tc.name)
		})
	}

	rec := env.do(http.MethodGet, "/api/stages/S-01/waitlist", nil)
	env.expectStatus(rec, http.StatusOK, "waitlist")
	var waitlist struct {
		Count int `json:"count"`
	}
	env.decodeBody(rec, &waitlist)
	if waitlist.Count != 0 {
		t.Fatalf("waitlist = %d entries, want none", waitlist.Count)
	}
}

// TestBulkReservationTellsCollisionsApartFromRejections checks the bulk endpoint.
func TestBulkReservationTellsCollisionsApartFromRejections(t *testing.T) {
	env := newEnv(t)

	rec := env.do(http.MethodPost, "/api/reservations/bulk", map[string]any{
		"requests": []map[string]any{
			reservationPayload("S-01", "P-DRAGON", 9, 12),
			reservationPayload("S-01", "P-HARBOR", 10, 13),
			reservationPayload("S-02", "P-DRAGON", 9, 12),
			reservationPayload("S-99", "P-DRAGON", 9, 12),
		},
	})
	env.expectStatus(rec, http.StatusOK, "bulk reservation")

	var result struct {
		Requested   int      `json:"requested"`
		Booked      int      `json:"booked"`
		Waitlisted  int      `json:"waitlisted"`
		Rejected    int      `json:"rejected"`
		BookingIDs  []string `json:"booking_ids"`
		WaitlistIDs []string `json:"waitlist_ids"`
	}
	env.decodeBody(rec, &result)

	if result.Requested != 4 {
		t.Fatalf("requested = %d, want 4", result.Requested)
	}
	if result.Booked != 2 {
		t.Errorf("booked = %d, want 2", result.Booked)
	}
	if result.Waitlisted != 1 {
		t.Errorf("waitlisted = %d, want 1", result.Waitlisted)
	}
	if result.Rejected != 1 {
		t.Errorf("rejected = %d, want 1", result.Rejected)
	}
	if len(result.BookingIDs) != 2 || len(result.WaitlistIDs) != 1 {
		t.Fatalf("result = %+v", result)
	}
}

// TestStageLoadsCountWaitlistedRequests checks that the load report follows both
// the bookings and the waitlist.
func TestStageLoadsCountWaitlistedRequests(t *testing.T) {
	env := newEnv(t)

	for _, payload := range []map[string]any{
		reservationPayload("S-01", "P-DRAGON", 9, 12),
		reservationPayload("S-01", "P-HARBOR", 10, 13),
	} {
		rec := env.do(http.MethodPost, "/api/reservations", payload)
		if rec.Code != http.StatusCreated && rec.Code != http.StatusAccepted {
			t.Fatalf("reservation: status = %d, body = %s", rec.Code, rec.Body.String())
		}
	}

	rec := env.do(http.MethodGet, "/api/report/stage-loads", nil)
	env.expectStatus(rec, http.StatusOK, "stage loads")
	var loads struct {
		Items []struct {
			StageID     string `json:"stage_id"`
			Bookings    int    `json:"bookings"`
			BookedHours int    `json:"booked_hours"`
			Waitlisted  int    `json:"waitlisted"`
		} `json:"items"`
	}
	env.decodeBody(rec, &loads)
	if len(loads.Items) != 3 {
		t.Fatalf("loads = %d, want 3", len(loads.Items))
	}
	if loads.Items[0].StageID != "S-01" {
		t.Fatalf("loads are not sorted: %+v", loads.Items)
	}
	if loads.Items[0].Bookings != 1 || loads.Items[0].BookedHours != 3 {
		t.Fatalf("S-01 load = %+v, want one booking of three hours", loads.Items[0])
	}
	if loads.Items[0].Waitlisted != 1 {
		t.Fatalf("S-01 waitlisted = %d, want 1", loads.Items[0].Waitlisted)
	}
}
