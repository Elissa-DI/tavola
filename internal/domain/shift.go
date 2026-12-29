package domain

import (
	"fmt"
	"slices"
	"sort"
	"time"
	_ "time/tzdata" // venues pick a timezone; servers may ship without a zone database

	"github.com/google/uuid"
)

// Day is a calendar date with no time or zone, written "2006-01-02". It sorts
// and compares as text.
type Day string

const dayLayout = "2006-01-02"

// ParseDay validates a calendar date.
func ParseDay(s string) (Day, error) {
	t, err := time.Parse(dayLayout, s)
	if err != nil {
		return "", fmt.Errorf("%w: %q is not a date", ErrInvalidInput, s)
	}
	return Day(t.Format(dayLayout)), nil
}

// DayOf returns the calendar date it is in loc at t.
func DayOf(t time.Time, loc *time.Location) Day { return Day(t.In(loc).Format(dayLayout)) }

func (d Day) utc() time.Time {
	t, _ := time.Parse(dayLayout, string(d))
	return t
}

// Add moves the date by n days.
func (d Day) Add(n int) Day { return Day(d.utc().AddDate(0, 0, n).Format(dayLayout)) }

// Weekday is the ISO weekday, 1 for Monday to 7 for Sunday.
func (d Day) Weekday() int { return (int(d.utc().Weekday())+6)%7 + 1 }

// Monday returns the first day of the date's week.
func (d Day) Monday() Day { return d.Add(1 - d.Weekday()) }

// At returns the instant a wall clock in loc shows minute (after midnight) on
// this date. When clocks go back and the time happens twice it is the first
// one; when they go forward and it never happens it moves on by the gap.
func (d Day) At(minute int, loc *time.Location) time.Time {
	wall := d.utc().Add(time.Duration(minute) * time.Minute)
	offset := func(t time.Time) time.Duration {
		_, s := t.In(loc).Zone()
		return time.Duration(s) * time.Second
	}
	before := wall.Add(-offset(wall.Add(-24 * time.Hour)))
	after := wall.Add(-offset(wall.Add(24 * time.Hour)))
	reads := func(t time.Time) bool { return t.Add(offset(t)).Equal(wall) }
	if !reads(before) && reads(after) {
		return after
	}
	return before
}

// LoadZone resolves an IANA timezone name such as "Africa/Kigali".
func LoadZone(name string) (*time.Location, error) {
	if name == "" || name == "Local" {
		return nil, fmt.Errorf("%w: choose a timezone", ErrInvalidInput)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a known timezone", ErrInvalidInput, name)
	}
	return loc, nil
}

// ShiftColors are the colour keys a shift may use. The UI maps them to its theme.
var ShiftColors = []string{"emerald", "sky", "amber", "rose", "violet", "slate"}

// ShiftTemplate is a reusable shift. Times are wall-clock minutes after midnight
// in the venue's timezone; an end at or before the start is on the next day.
type ShiftTemplate struct {
	BaseEntity
	VenueID      uuid.UUID `json:"venue_id"`
	Name         string    `json:"name"`
	StartMinute  int       `json:"start_minute"`
	EndMinute    int       `json:"end_minute"`
	Color        string    `json:"color"`
	Days         []int     `json:"days"` // ISO weekdays it runs on
	BreakMinutes int       `json:"break_minutes"`
	MinStaff     int       `json:"min_staff"`
	// TakesOrders reports whether people on this shift receive orders and calls,
	// provided their role lets them take orders.
	TakesOrders    bool      `json:"takes_orders"`
	TimesChangedAt time.Time `json:"-"`
}

// Length is the shift's nominal duration in minutes.
func (t ShiftTemplate) Length() int {
	n := t.EndMinute - t.StartMinute
	if n <= 0 {
		n += 24 * 60
	}
	return n
}

// window returns the instants the shift starts and ends when it starts on d.
func (t ShiftTemplate) window(d Day, loc *time.Location) (start, end time.Time) {
	start = d.At(t.StartMinute, loc)
	end = d.At(t.StartMinute+t.Length(), loc)
	if !end.After(start) { // the clock jumped over the whole shift
		end = start.Add(time.Duration(t.Length()) * time.Minute)
	}
	return start, end
}

// ShiftAssignment puts one person on a template on the listed weekdays between
// two dates. A single day has StartDate equal to EndDate.
type ShiftAssignment struct {
	BaseEntity
	VenueID    uuid.UUID  `json:"venue_id"`
	UserID     uuid.UUID  `json:"user_id"`
	TemplateID uuid.UUID  `json:"template_id"`
	Days       []int      `json:"days"`
	StartDate  Day        `json:"start_date"`
	EndDate    *Day       `json:"end_date"`
	CreatedBy  *uuid.UUID `json:"created_by,omitempty"`
}

// OneOff reports whether the assignment is for a single day.
func (a ShiftAssignment) OneOff() bool { return a.EndDate != nil && *a.EndDate == a.StartDate }

// Covers reports whether the pattern includes a shift starting on d, before
// exceptions.
func (a ShiftAssignment) Covers(d Day) bool {
	return d >= a.StartDate && (a.EndDate == nil || d <= *a.EndDate) && slices.Contains(a.Days, d.Weekday())
}

// ShiftExceptionKind is what happens to one day of an assignment.
type ShiftExceptionKind string

const (
	ShiftOff  ShiftExceptionKind = "off"  // nobody works it
	ShiftSwap ShiftExceptionKind = "swap" // the replacement works it
)

// ShiftException changes one day of one assignment.
type ShiftException struct {
	ID                uuid.UUID          `json:"id"`
	VenueID           uuid.UUID          `json:"venue_id"`
	AssignmentID      uuid.UUID          `json:"assignment_id"`
	Date              Day                `json:"date"`
	Kind              ShiftExceptionKind `json:"kind"`
	ReplacementUserID *uuid.UUID         `json:"replacement_user_id,omitempty"`
	Note              string             `json:"note"`
	CreatedBy         *uuid.UUID         `json:"created_by,omitempty"`
	CreatedAt         time.Time          `json:"created_at"`
}

// ShiftOccurrence is one real shift: a person, a start and an end.
type ShiftOccurrence struct {
	AssignmentID uuid.UUID `json:"assignment_id"`
	TemplateID   uuid.UUID `json:"template_id"`
	ShiftName    string    `json:"shift_name"`
	Color        string    `json:"color"`
	UserID       uuid.UUID `json:"user_id"`
	// OriginalUserID is set when the shift was swapped away from that person.
	OriginalUserID *uuid.UUID `json:"original_user_id,omitempty"`
	ExceptionID    *uuid.UUID `json:"exception_id,omitempty"`
	Date           Day        `json:"date"` // the day it starts
	StartAt        time.Time  `json:"start_at"`
	EndAt          time.Time  `json:"end_at"`
	BreakMinutes   int        `json:"break_minutes"`
	TakesOrders    bool       `json:"takes_orders"`
	OneOff         bool       `json:"one_off"`
	// Since is when the roster last came to say this. A shift added halfway
	// through starts then, not at its scheduled start.
	Since time.Time `json:"-"`
}

type shiftDay struct {
	assignment uuid.UUID
	date       Day
}

// Roster is everything needed to work out who works when. It does no I/O.
type Roster struct {
	Templates   map[uuid.UUID]ShiftTemplate // includes deleted ones, for past weeks
	Assignments []ShiftAssignment
	exceptions  map[shiftDay]ShiftException
}

// NewRoster indexes a venue's shift rows.
func NewRoster(templates []ShiftTemplate, assignments []ShiftAssignment, exceptions []ShiftException) Roster {
	r := Roster{
		Templates:   make(map[uuid.UUID]ShiftTemplate, len(templates)),
		Assignments: assignments,
		exceptions:  make(map[shiftDay]ShiftException, len(exceptions)),
	}
	for _, t := range templates {
		r.Templates[t.ID] = t
	}
	for _, e := range exceptions {
		r.exceptions[shiftDay{e.AssignmentID, e.Date}] = e
	}
	return r
}

// Exception returns the change made to one day of an assignment, if any.
func (r Roster) Exception(assignment uuid.UUID, d Day) (ShiftException, bool) {
	e, ok := r.exceptions[shiftDay{assignment, d}]
	return e, ok
}

// Assignment finds an assignment by id.
func (r Roster) Assignment(id uuid.UUID) (ShiftAssignment, bool) {
	for _, a := range r.Assignments {
		if a.ID == id {
			return a, true
		}
	}
	return ShiftAssignment{}, false
}

// worker returns who works the assignment on d, or false when nobody does.
func (r Roster) worker(a ShiftAssignment, d Day) (uuid.UUID, *ShiftException, bool) {
	if !a.Covers(d) {
		return uuid.Nil, nil, false
	}
	e, changed := r.Exception(a.ID, d)
	switch {
	case !changed:
		return a.UserID, nil, true
	case e.Kind == ShiftSwap && e.ReplacementUserID != nil:
		return *e.ReplacementUserID, &e, true
	default:
		return uuid.Nil, &e, false
	}
}

// Worker returns who works the assignment on d after exceptions, or false when
// nobody does.
func (r Roster) Worker(a ShiftAssignment, d Day) (uuid.UUID, bool) {
	user, _, ok := r.worker(a, d)
	return user, ok
}

// SetException and ClearException change the roster in memory, so an edit can
// be checked before it is stored.
func (r Roster) SetException(e ShiftException) { r.exceptions[shiftDay{e.AssignmentID, e.Date}] = e }

// ClearException removes the exception on one day of an assignment.
func (r Roster) ClearException(assignment uuid.UUID, d Day) {
	delete(r.exceptions, shiftDay{assignment, d})
}

// Exceptions lists every exception, in no particular order.
func (r Roster) Exceptions() []ShiftException {
	out := make([]ShiftException, 0, len(r.exceptions))
	for _, e := range r.exceptions {
		out = append(out, e)
	}
	return out
}

// OccurrenceOn resolves one day of one assignment.
func (r Roster) OccurrenceOn(a ShiftAssignment, d Day, loc *time.Location) (ShiftOccurrence, bool) {
	t, ok := r.Templates[a.TemplateID]
	if !ok {
		return ShiftOccurrence{}, false
	}
	user, e, ok := r.worker(a, d)
	if !ok {
		return ShiftOccurrence{}, false
	}
	start, end := t.window(d, loc)
	o := ShiftOccurrence{
		AssignmentID: a.ID, TemplateID: t.ID, ShiftName: t.Name, Color: t.Color,
		UserID: user, Date: d, StartAt: start, EndAt: end, BreakMinutes: t.BreakMinutes,
		TakesOrders: t.TakesOrders, OneOff: a.OneOff(), Since: a.CreatedAt,
	}
	if t.TimesChangedAt.After(o.Since) {
		o.Since = t.TimesChangedAt
	}
	if e != nil {
		owner := a.UserID
		o.OriginalUserID, o.ExceptionID = &owner, &e.ID
		if e.CreatedAt.After(o.Since) {
			o.Since = e.CreatedAt
		}
	}
	return o, true
}

// Occurrences lists the shifts that overlap [from, to), earliest first.
func (r Roster) Occurrences(from, to time.Time, loc *time.Location) []ShiftOccurrence {
	out := []ShiftOccurrence{}
	// A shift lasts under 24 hours, so one that started two local days ago is
	// over even on the day the clocks go back.
	last := DayOf(to, loc)
	for d := DayOf(from, loc).Add(-2); d <= last; d = d.Add(1) {
		for _, a := range r.Assignments {
			if o, ok := r.OccurrenceOn(a, d, loc); ok && o.EndAt.After(from) && o.StartAt.Before(to) {
				out = append(out, o)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartAt.Before(out[j].StartAt) })
	return out
}

// OnNow lists the shifts running at now. A shift includes its start and not its
// end, so back-to-back shifts never overlap.
func (r Roster) OnNow(now time.Time, loc *time.Location) []ShiftOccurrence {
	return r.Occurrences(now, now.Add(time.Nanosecond), loc)
}

// nextShiftHorizon is how far ahead NextFor looks. Assignments may start at
// most a year out.
const nextShiftHorizon = 380

// NextFor returns the first shift a person starts after now, or nil.
func (r Roster) NextFor(user uuid.UUID, now time.Time, loc *time.Location) *ShiftOccurrence {
	mine := Roster{Templates: r.Templates, exceptions: r.exceptions}
	for _, a := range r.Assignments {
		if r.involves(a, user) {
			mine.Assignments = append(mine.Assignments, a)
		}
	}
	today := DayOf(now, loc)
	for d, last := today.Add(-1), today.Add(nextShiftHorizon); d <= last && len(mine.Assignments) > 0; d = d.Add(1) {
		var best *ShiftOccurrence
		for _, a := range mine.Assignments {
			o, ok := mine.OccurrenceOn(a, d, loc)
			if ok && o.UserID == user && o.StartAt.After(now) && (best == nil || o.StartAt.Before(best.StartAt)) {
				best = &o
			}
		}
		if best != nil {
			return best
		}
	}
	return nil
}

// involves reports whether a person may ever work an assignment.
func (r Roster) involves(a ShiftAssignment, user uuid.UUID) bool {
	if a.UserID == user {
		return true
	}
	for k, e := range r.exceptions {
		if k.assignment == a.ID && e.ReplacementUserID != nil && *e.ReplacementUserID == user {
			return true
		}
	}
	return false
}

// ShiftOverlap is two shifts that ask one person to be in two places.
type ShiftOverlap struct {
	UserID        uuid.UUID
	First, Second string // shift names
	FirstDate     Day
	SecondDate    Day
}

// Overlap returns the first double booking of a person from a date on, or nil.
// It compares wall-clock times, so a clock change can neither hide nor cause one.
func (r Roster) Overlap(user uuid.UUID, from Day) *ShiftOverlap {
	var mine []ShiftAssignment
	last := from // after this day every pattern left is purely weekly
	for _, a := range r.Assignments {
		if !r.involves(a, user) {
			continue
		}
		mine = append(mine, a)
		last = max(last, a.StartDate)
		if a.EndDate != nil {
			last = max(last, *a.EndDate)
		}
		for k := range r.exceptions {
			if k.assignment == a.ID {
				last = max(last, k.date)
			}
		}
	}
	type span struct {
		start, end int
		name       string
		date       Day
	}
	var spans []span
	base := from.Add(-1)
	for i, d := 0, base; d <= last.Add(14); i, d = i+1, d.Add(1) {
		for _, a := range mine {
			t, ok := r.Templates[a.TemplateID]
			if w, _, works := r.worker(a, d); ok && works && w == user {
				start := i*24*60 + t.StartMinute
				spans = append(spans, span{start, start + t.Length(), t.Name, d})
			}
		}
	}
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	for i := 1; i < len(spans); i++ {
		if p, s := spans[i-1], spans[i]; s.start < p.end {
			return &ShiftOverlap{UserID: user, First: p.name, FirstDate: p.date, Second: s.name, SecondDate: s.date}
		}
	}
	return nil
}

// CoverageGap is a shift with fewer people than it needs.
type CoverageGap struct {
	TemplateID uuid.UUID `json:"template_id"`
	Date       Day       `json:"date"`
	Needed     int       `json:"needed"`
	Assigned   int       `json:"assigned"`
}

// Gaps lists the short-staffed shifts in the days from from that are not over
// yet. Only people available() accepts count.
func (r Roster) Gaps(from Day, days int, now time.Time, loc *time.Location, available func(uuid.UUID) bool) []CoverageGap {
	templates := make([]ShiftTemplate, 0, len(r.Templates))
	for _, t := range r.Templates {
		if !t.IsDeleted() && t.MinStaff > 0 {
			templates = append(templates, t)
		}
	}
	sort.Slice(templates, func(i, j int) bool {
		if templates[i].StartMinute != templates[j].StartMinute {
			return templates[i].StartMinute < templates[j].StartMinute
		}
		return templates[i].Name < templates[j].Name
	})
	gaps := []CoverageGap{}
	for i := 0; i < days; i++ {
		d := from.Add(i)
		for _, t := range templates {
			if _, end := t.window(d, loc); !slices.Contains(t.Days, d.Weekday()) || !end.After(now) {
				continue
			}
			n := 0
			for _, a := range r.Assignments {
				if a.TemplateID != t.ID {
					continue
				}
				if w, _, ok := r.worker(a, d); ok && available(w) {
					n++
				}
			}
			if n < t.MinStaff {
				gaps = append(gaps, CoverageGap{TemplateID: t.ID, Date: d, Needed: t.MinStaff, Assigned: n})
			}
		}
	}
	return gaps
}

// ShiftCloseReason says why an attendance record was closed.
type ShiftCloseReason string

const (
	CloseEnded     ShiftCloseReason = "ended"      // reached its scheduled end
	CloseLeftEarly ShiftCloseReason = "left_early" // switched off before the end
	CloseRemoved   ShiftCloseReason = "removed"    // taken off the shift, or lost access
)

// ShiftAttendance records that a person worked a shift.
type ShiftAttendance struct {
	ID             uuid.UUID        `json:"id"`
	VenueID        uuid.UUID        `json:"venue_id"`
	UserID         uuid.UUID        `json:"user_id"`
	UserName       string           `json:"user_name,omitempty"` // read only, set by listings
	AssignmentID   uuid.UUID        `json:"assignment_id"`
	TemplateID     uuid.UUID        `json:"template_id"`
	ShiftName      string           `json:"shift_name"`
	Date           Day              `json:"date"`
	ScheduledStart time.Time        `json:"scheduled_start"`
	ScheduledEnd   time.Time        `json:"scheduled_end"`
	BreakMinutes   int              `json:"break_minutes"`
	ClockedInAt    time.Time        `json:"clocked_in_at"`
	ClockedOutAt   *time.Time       `json:"clocked_out_at"`
	CloseReason    ShiftCloseReason `json:"close_reason"`
}

// ShiftPerson is a staff member as the roster sees them.
type ShiftPerson struct {
	ID        uuid.UUID  `json:"id"`
	FirstName string     `json:"first_name"`
	LastName  string     `json:"last_name"`
	Email     string     `json:"email"`
	Status    UserStatus `json:"status"`
	Roles     []string   `json:"roles"`
	// TakesOrders reports whether one of their roles may take orders.
	TakesOrders bool `json:"takes_orders"`
	// Available is the on-shift switch used for dispatch; AvailableAt is when it
	// was last set, nil if never.
	Available   bool       `json:"available"`
	AvailableAt *time.Time `json:"-"`
}

// Name is how the person is shown.
func (p ShiftPerson) Name() string {
	switch {
	case p.FirstName != "" && p.LastName != "":
		return p.FirstName + " " + p.LastName
	case p.FirstName+p.LastName != "":
		return p.FirstName + p.LastName
	default:
		return p.Email
	}
}

// ShiftSync is what the activation job has to write.
type ShiftSync struct {
	Open         []ShiftAttendance  // new records
	Update       []ShiftAttendance  // existing records, changed
	Availability map[uuid.UUID]bool // on-shift switches to set
}

// PlanShiftSync compares the roster at now with the attendance written so far.
// It is a pure function of stored state, so running it twice, late, or after a
// restart gives the same result as running it on time.
//
// The switch is only touched when a shift starts or ends. A person who changed
// it by hand after that moment keeps their choice until the next one.
func PlanShiftSync(now time.Time, r Roster, loc *time.Location, people map[uuid.UUID]ShiftPerson, records []ShiftAttendance) ShiftSync {
	type key struct {
		shiftDay
		user uuid.UUID
	}
	current := map[key]ShiftOccurrence{}
	for _, o := range r.OnNow(now, loc) {
		if people[o.UserID].Status == UserActive {
			current[key{shiftDay{o.AssignmentID, o.Date}, o.UserID}] = o
		}
	}

	type flip struct {
		on bool
		at time.Time
	}
	flips := map[uuid.UUID]flip{}
	set := func(user, template uuid.UUID, on bool, at time.Time) {
		if !people[user].TakesOrders || !r.Templates[template].TakesOrders {
			return
		}
		// A start beats the end of the shift before it.
		if f, ok := flips[user]; !ok || on || !f.on {
			flips[user] = flip{on, at}
		}
	}

	plan := ShiftSync{Availability: map[uuid.UUID]bool{}}
	known := map[key]bool{}
	for _, rec := range records {
		k := key{shiftDay{rec.AssignmentID, rec.Date}, rec.UserID}
		known[k] = true
		o, running := current[k]
		open := rec.ClockedOutAt == nil
		switch {
		case running && open:
			if rec.ScheduledStart.Equal(o.StartAt) && rec.ScheduledEnd.Equal(o.EndAt) && rec.ShiftName == o.ShiftName {
				continue
			}
			rec.ScheduledStart, rec.ScheduledEnd, rec.ShiftName, rec.BreakMinutes = o.StartAt, o.EndAt, o.ShiftName, o.BreakMinutes
			plan.Update = append(plan.Update, rec)

		case running && (rec.CloseReason == CloseRemoved ||
			rec.CloseReason == CloseEnded && o.EndAt.After(rec.ScheduledEnd)):
			// Put back on the shift, or the shift was extended.
			rec.ScheduledStart, rec.ScheduledEnd, rec.ShiftName, rec.BreakMinutes = o.StartAt, o.EndAt, o.ShiftName, o.BreakMinutes
			rec.ClockedOutAt, rec.CloseReason = nil, ""
			plan.Update = append(plan.Update, rec)
			set(rec.UserID, rec.TemplateID, true, now)

		case !running && open:
			at, reason := now, CloseRemoved
			if !rec.ScheduledEnd.After(now) {
				at, reason = rec.ScheduledEnd, CloseEnded
			}
			boundary := at
			// Losing access switches people off too; only the working can leave early.
			if p := people[rec.UserID]; p.Status == UserActive && p.TakesOrders && !p.Available && p.AvailableAt != nil &&
				p.AvailableAt.After(rec.ClockedInAt) && p.AvailableAt.Before(at) {
				at, reason = *p.AvailableAt, CloseLeftEarly
			}
			rec.ClockedOutAt, rec.CloseReason = &at, reason
			plan.Update = append(plan.Update, rec)
			set(rec.UserID, rec.TemplateID, false, boundary)
		}
	}
	for k, o := range current {
		if known[k] {
			continue
		}
		in := o.StartAt
		if o.Since.After(in) {
			in = o.Since
		}
		plan.Open = append(plan.Open, ShiftAttendance{
			ID: uuid.New(), UserID: o.UserID, AssignmentID: o.AssignmentID, TemplateID: o.TemplateID,
			ShiftName: o.ShiftName, Date: o.Date, ScheduledStart: o.StartAt, ScheduledEnd: o.EndAt,
			BreakMinutes: o.BreakMinutes, ClockedInAt: in,
		})
		set(o.UserID, o.TemplateID, true, in)
	}
	for user, f := range flips {
		p := people[user]
		changedByHand := p.AvailableAt != nil && p.AvailableAt.After(f.at)
		if p.Available != f.on && !changedByHand {
			plan.Availability[user] = f.on
		}
	}
	return plan
}
