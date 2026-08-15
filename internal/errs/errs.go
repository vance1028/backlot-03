// Package errs defines the sentinel errors shared by every backlot package.
//
// Callers classify failures with errors.Is against these sentinels instead of
// comparing message text, because every service layer adds its own context to
// the errors it returns.
package errs

import "errors"

var (
	// ErrNotFound reports that a requested record does not exist.
	ErrNotFound = errors.New("record not found")

	// ErrConflict reports that a request collides with an existing record, for
	// example two bookings that want the same stage at the same time.
	ErrConflict = errors.New("record conflict")

	// ErrInvalid reports a malformed or semantically invalid request.
	ErrInvalid = errors.New("invalid request")

	// ErrIllegalTransition reports a construction or acceptance state change
	// that the workflow forbids.
	ErrIllegalTransition = errors.New("illegal status transition")

	// ErrNotReady reports that a prerequisite is missing, for example shooting
	// on a set that has not passed acceptance yet.
	ErrNotReady = errors.New("prerequisite not ready")

	// ErrRender reports that an artefact could not be rendered completely.
	ErrRender = errors.New("render failed")
)

// Permanent reports whether err describes a condition that keeps failing no
// matter how often the operation is retried.
func Permanent(err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrNotFound),
		errors.Is(err, ErrInvalid),
		errors.Is(err, ErrIllegalTransition),
		errors.Is(err, ErrConflict):
		return true
	default:
		return false
	}
}
