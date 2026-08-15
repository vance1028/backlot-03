// Package model holds the backlot domain types.
//
// backlot is the production backend of a film base: it tracks the practical
// sets that are built on the lot, the acceptance of every structure, the stage
// and zone bookings of the crews, the shooting days and the daily box office of
// the finished pictures.
package model

import (
	"sort"
	"time"
)

// DateLayout is the calendar date layout used across the whole service.
const DateLayout = "2006-01-02"

// Yi is one hundred million yuan, the unit Chinese box office reports use.
const Yi int64 = 100_000_000

// Production is one picture shot on the lot.
type Production struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Studio      string `json:"studio,omitempty"`
	ReleaseDate string `json:"release_date,omitempty"`
	// PreviewDate is the day the paid previews started, when there were any.
	PreviewDate string `json:"preview_date,omitempty"`
	Genre       string `json:"genre,omitempty"`
}

// Zone is one area of the film base that hosts a practical set.
type Zone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// ProductionID names the picture the zone was built for.
	ProductionID string `json:"production_id,omitempty"`
	// PlannedAreaSqm is the area the zone was designed for, in square metres.
	PlannedAreaSqm int `json:"planned_area_sqm"`
	// PlannedStructures is the number of structures the design calls for.
	PlannedStructures int    `json:"planned_structures"`
	Style             string `json:"style,omitempty"`
	Note              string `json:"note,omitempty"`
}

// BuildStatus is the construction state of one structure.
type BuildStatus string

// Construction states of a structure.
const (
	StatusPlanned   BuildStatus = "planned"
	StatusBuilding  BuildStatus = "building"
	StatusInspected BuildStatus = "inspected"
	StatusStruck    BuildStatus = "struck"
)

// KnownBuildStatuses lists the construction states in order.
func KnownBuildStatuses() []BuildStatus {
	return []BuildStatus{StatusPlanned, StatusBuilding, StatusInspected, StatusStruck}
}

// ValidBuildStatus reports whether s is a known construction state.
func ValidBuildStatus(s BuildStatus) bool {
	for _, known := range KnownBuildStatuses() {
		if known == s {
			return true
		}
	}
	return false
}

// Acceptance is the record of one acceptance inspection.
type Acceptance struct {
	Inspector string   `json:"inspector"`
	Date      string   `json:"date"`
	Passed    bool     `json:"passed"`
	Findings  []string `json:"findings,omitempty"`
}

// Clone returns a deep copy of the acceptance record.
func (a *Acceptance) Clone() *Acceptance {
	if a == nil {
		return nil
	}
	out := *a
	if a.Findings != nil {
		out.Findings = make([]string, len(a.Findings))
		copy(out.Findings, a.Findings)
	}
	return &out
}

// SetStructure is one building of a practical set.
type SetStructure struct {
	ID      string      `json:"id"`
	ZoneID  string      `json:"zone_id"`
	Name    string      `json:"name"`
	Kind    string      `json:"kind,omitempty"`
	AreaSqm int         `json:"area_sqm"`
	Floors  int         `json:"floors"`
	Status  BuildStatus `json:"status"`
	// Acceptance holds the inspection record. It is nil until the structure has
	// been inspected for the first time.
	Acceptance *Acceptance `json:"acceptance,omitempty"`
}

// Clone returns a deep copy of the structure.
func (s *SetStructure) Clone() *SetStructure {
	if s == nil {
		return nil
	}
	out := *s
	out.Acceptance = s.Acceptance.Clone()
	return &out
}

// Accepted reports whether the structure already passed acceptance.
//
// A structure that has never been inspected has no acceptance record and is
// therefore not accepted.
func (s *SetStructure) Accepted() bool {
	if s == nil || s.Acceptance == nil {
		return false
	}
	return s.Acceptance.Passed
}

// Inspected reports whether the structure has an acceptance record at all.
func (s *SetStructure) Inspected() bool {
	return s != nil && s.Acceptance != nil
}

// Stage is an indoor sound stage of the film base.
type Stage struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	AreaSqm  int    `json:"area_sqm"`
	OpenHour int    `json:"open_hour"`
	ShutHour int    `json:"shut_hour"`
}

// OpenHours returns the number of hours the stage can be booked per day.
func (s Stage) OpenHours() int {
	if s.ShutHour <= s.OpenHour {
		return 0
	}
	return s.ShutHour - s.OpenHour
}

// Booking is one crew reservation of a stage.
//
// The booked window is the half open interval [StartHour, EndHour).
type Booking struct {
	ID           string `json:"id"`
	StageID      string `json:"stage_id"`
	ProductionID string `json:"production_id"`
	Date         string `json:"date"`
	StartHour    int    `json:"start_hour"`
	EndHour      int    `json:"end_hour"`
	Crew         string `json:"crew,omitempty"`
}

// Overlaps reports whether two bookings of the same stage and day collide.
func (b Booking) Overlaps(other Booking) bool {
	if b.StageID != other.StageID || b.Date != other.Date {
		return false
	}
	return b.StartHour < other.EndHour && other.StartHour < b.EndHour
}

// Clone copies the booking value.
func (b *Booking) Clone() *Booking {
	if b == nil {
		return nil
	}
	out := *b
	return &out
}

// WaitlistEntry is a booking request that could not be granted because the
// stage was already taken.
type WaitlistEntry struct {
	ID           string    `json:"id"`
	StageID      string    `json:"stage_id"`
	ProductionID string    `json:"production_id"`
	Date         string    `json:"date"`
	StartHour    int       `json:"start_hour"`
	EndHour      int       `json:"end_hour"`
	Crew         string    `json:"crew,omitempty"`
	Position     int       `json:"position"`
	BlockedBy    string    `json:"blocked_by,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// Clone copies the waitlist entry value.
func (w *WaitlistEntry) Clone() *WaitlistEntry {
	if w == nil {
		return nil
	}
	out := *w
	return &out
}

// Scene is one scene planned for a shooting day.
type Scene struct {
	Number string `json:"number"`
	// StructureID names the set structure the scene is shot on.
	StructureID string `json:"structure_id"`
	Synopsis    string `json:"synopsis,omitempty"`
	Pages       int    `json:"pages"`
}

// ShootDay is the call sheet of one shooting day.
type ShootDay struct {
	ID           string  `json:"id"`
	ProductionID string  `json:"production_id"`
	Date         string  `json:"date"`
	ZoneID       string  `json:"zone_id,omitempty"`
	Unit         string  `json:"unit,omitempty"`
	Scenes       []Scene `json:"scenes,omitempty"`
}

// Clone returns a deep copy of the call sheet.
func (d *ShootDay) Clone() *ShootDay {
	if d == nil {
		return nil
	}
	out := *d
	if d.Scenes != nil {
		out.Scenes = make([]Scene, len(d.Scenes))
		copy(out.Scenes, d.Scenes)
	}
	return &out
}

// TotalPages returns the script pages planned for the day.
func (d *ShootDay) TotalPages() int {
	total := 0
	for _, scene := range d.Scenes {
		total += scene.Pages
	}
	return total
}

// ReleaseKind tells paid previews apart from the regular run.
type ReleaseKind string

// Release kinds of a box office day.
const (
	ReleasePreview ReleaseKind = "preview"
	ReleaseRegular ReleaseKind = "regular"
)

// BoxOfficeEntry is the box office of one picture on one day, in yuan.
type BoxOfficeEntry struct {
	ProductionID string      `json:"production_id"`
	Date         string      `json:"date"`
	Kind         ReleaseKind `json:"kind"`
	Gross        int64       `json:"gross"`
	Admissions   int         `json:"admissions"`
	Screenings   int         `json:"screenings"`
}

// SortEntriesByDate orders box office entries by date, then by kind so that a
// paid preview of a day comes before the regular run of the same day.
func SortEntriesByDate(entries []BoxOfficeEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Date != entries[j].Date {
			return entries[i].Date < entries[j].Date
		}
		return entries[i].Kind == ReleasePreview && entries[j].Kind != ReleasePreview
	})
}

// ParseDate parses a calendar date in the service wide layout.
func ParseDate(value string) (time.Time, error) {
	return time.Parse(DateLayout, value)
}

// FormatDate renders a calendar date in the service wide layout.
func FormatDate(t time.Time) string {
	return t.Format(DateLayout)
}

// FormatYi renders an amount in yuan as a count of 亿 with two decimals.
func FormatYi(amount int64) string {
	whole := amount / Yi
	fraction := (amount % Yi) / 1_000_000
	if fraction < 0 {
		fraction = -fraction
	}
	return formatInt(whole) + "." + twoDigits(int(fraction)) + "亿"
}

func formatInt(value int64) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	digits := make([]byte, 0, 20)
	for value > 0 {
		digits = append(digits, byte('0'+value%10))
		value /= 10
	}
	if negative {
		digits = append(digits, '-')
	}
	for i, j := 0, len(digits)-1; i < j; i, j = i+1, j-1 {
		digits[i], digits[j] = digits[j], digits[i]
	}
	return string(digits)
}

func twoDigits(value int) string {
	if value < 0 {
		value = -value
	}
	value %= 100
	return string([]byte{byte('0' + value/10), byte('0' + value%10)})
}
