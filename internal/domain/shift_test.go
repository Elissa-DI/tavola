package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := LoadZone(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func at(t *testing.T, loc *time.Location, s string) time.Time {
	t.Helper()
	v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func tmpl(name string, start, end int) ShiftTemplate {
	return ShiftTemplate{
		BaseEntity: BaseEntity{ID: uuid.New()}, Name: name, StartMinute: start * 60, EndMinute: end * 60,
		Days: []int{1, 2, 3, 4, 5, 6, 7}, MinStaff: 1, TakesOrders: true,
	}
}

func assign(user uuid.UUID, tm ShiftTemplate, start Day, end *Day, days ...int) ShiftAssignment {
	return ShiftAssignment{BaseEntity: BaseEntity{ID: uuid.New()}, UserID: user, TemplateID: tm.ID, Days: days, StartDate: start, EndDate: end}
}

func day(d Day) *Day { return &d }

func TestDay(t *testing.T) {
	if got := Day("2026-12-28").Weekday(); got != 1 {
		t.Fatalf("2026-12-28 is a Monday, got %d", got)
	}
	if got := Day("2027-01-03").Weekday(); got != 7 {
		t.Fatalf("Sunday must be 7, got %d", got)
	}
	if got := Day("2027-01-03").Monday(); got != "2026-12-28" {
		t.Fatalf("a week can span two years, got %s", got)
	}
	if _, err := ParseDay("2026-02-30"); err == nil {
		t.Fatal("impossible dates must be refused")
	}
	for _, bad := range []string{"", "Local", "Mars/Olympus"} {
		if _, err := LoadZone(bad); err == nil {
			t.Fatalf("timezone %q must be refused", bad)
		}
	}
}

func TestDayAtAroundClockChanges(t *testing.T) {
	paris := zone(t, "Europe/Paris")
	cases := []struct {
		name   string
		day    Day
		minute int
		utc    string
	}{
		{"winter", "2026-01-15", 18 * 60, "2026-01-15T17:00:00Z"},
		{"summer", "2026-07-15", 18 * 60, "2026-07-15T16:00:00Z"},
		{"skipped hour moves on", "2026-03-29", 150, "2026-03-29T01:30:00Z"}, // 02:30 becomes 03:30
		{"after the skip", "2026-03-29", 180, "2026-03-29T01:00:00Z"},
		{"repeated hour takes the first", "2026-10-25", 150, "2026-10-25T00:30:00Z"},
		{"after the repeat", "2026-10-25", 180, "2026-10-25T02:00:00Z"},
		{"past midnight", "2026-01-15", 26 * 60, "2026-01-16T01:00:00Z"},
	}
	for _, c := range cases {
		if got := c.day.At(c.minute, paris).UTC().Format(time.RFC3339); got != c.utc {
			t.Errorf("%s: got %s, want %s", c.name, got, c.utc)
		}
	}
	ny := zone(t, "America/New_York")
	if got := Day("2026-11-01").At(90, ny).UTC().Format(time.RFC3339); got != "2026-11-01T05:30:00Z" {
		t.Errorf("repeated hour west of Greenwich: got %s", got)
	}
}

func TestOvernightShift(t *testing.T) {
	kigali := zone(t, "Africa/Kigali")
	jane := uuid.New()
	evening := tmpl("Evening", 18, 2)
	// Sundays only: the shift crosses midnight and the end of the week.
	r := NewRoster([]ShiftTemplate{evening}, []ShiftAssignment{assign(jane, evening, "2026-12-01", nil, 7)}, nil)
	for _, c := range []struct {
		when string
		on   bool
	}{
		{"2026-12-27 17:59", false},
		{"2026-12-27 18:00", true},
		{"2026-12-28 00:30", true}, // Monday, still Sunday's shift
		{"2026-12-28 01:59", true},
		{"2026-12-28 02:00", false},
		{"2026-12-28 18:30", false},
		{"2026-12-20 23:00", true},
	} {
		got := r.OnNow(at(t, kigali, c.when), kigali)
		if (len(got) == 1) != c.on {
			t.Errorf("%s: on=%v, want %v", c.when, len(got) == 1, c.on)
		}
		if c.on && got[0].Date.Weekday() != 7 {
			t.Errorf("%s: shift must belong to the day it starts, got %s", c.when, got[0].Date)
		}
	}
	next := r.NextFor(jane, at(t, kigali, "2026-12-28 00:30"), kigali)
	if next == nil || next.Date != "2027-01-03" {
		t.Fatalf("next shift while on one must be next Sunday, got %+v", next)
	}
}

func TestTimezoneDecidesWhoIsOn(t *testing.T) {
	jane := uuid.New()
	morning := tmpl("Morning", 8, 12)
	r := NewRoster([]ShiftTemplate{morning}, []ShiftAssignment{assign(jane, morning, "2026-01-01", nil, 1, 2, 3, 4, 5, 6, 7)}, nil)
	now := time.Date(2026, 6, 10, 6, 30, 0, 0, time.UTC) // 08:30 in Kigali, 02:30 in New York
	if len(r.OnNow(now, zone(t, "Africa/Kigali"))) != 1 {
		t.Fatal("08:30 in Kigali is inside the shift")
	}
	if len(r.OnNow(now, zone(t, "America/New_York"))) != 0 {
		t.Fatal("02:30 in New York is not")
	}
}

func TestClockChangeKeepsWallClockHours(t *testing.T) {
	paris := zone(t, "Europe/Paris")
	night := tmpl("Night", 22, 6)
	r := NewRoster([]ShiftTemplate{night}, []ShiftAssignment{assign(uuid.New(), night, "2026-01-01", nil, 6)}, nil)
	length := func(d Day) time.Duration {
		o, ok := r.OccurrenceOn(r.Assignments[0], d, paris)
		if !ok {
			t.Fatalf("no shift on %s", d)
		}
		if got := o.EndAt.In(paris).Format("15:04"); got != "06:00" {
			t.Fatalf("%s ends at %s on the wall", d, got)
		}
		return o.EndAt.Sub(o.StartAt)
	}
	if got := length("2026-03-28"); got != 7*time.Hour {
		t.Fatalf("spring night is an hour shorter, got %s", got)
	}
	if got := length("2026-10-24"); got != 9*time.Hour {
		t.Fatalf("autumn night is an hour longer, got %s", got)
	}
	gap := ShiftTemplate{StartMinute: 135, EndMinute: 170}
	if s, e := gap.window("2026-03-29", paris); !e.After(s) {
		t.Fatal("a shift inside the skipped hour must still end after it starts")
	}
}

func TestExceptions(t *testing.T) {
	loc := zone(t, "Africa/Kigali")
	jane, bob := uuid.New(), uuid.New()
	late := tmpl("Late", 14, 22)
	a := assign(jane, late, "2026-12-01", nil, 1, 2, 3)
	mon, tue := Day("2026-12-28"), Day("2026-12-29")
	r := NewRoster([]ShiftTemplate{late}, []ShiftAssignment{a}, []ShiftException{
		{ID: uuid.New(), AssignmentID: a.ID, Date: mon, Kind: ShiftOff},
		{ID: uuid.New(), AssignmentID: a.ID, Date: tue, Kind: ShiftSwap, ReplacementUserID: &bob},
	})
	if got := r.OnNow(at(t, loc, "2026-12-28 15:00"), loc); len(got) != 0 {
		t.Fatal("nobody works a day off")
	}
	got := r.OnNow(at(t, loc, "2026-12-29 15:00"), loc)
	if len(got) != 1 || got[0].UserID != bob || got[0].OriginalUserID == nil || *got[0].OriginalUserID != jane {
		t.Fatalf("Bob must work Jane's Tuesday, got %+v", got)
	}
	if n := r.NextFor(jane, at(t, loc, "2026-12-28 10:00"), loc); n == nil || n.Date != "2026-12-30" {
		t.Fatalf("Jane's next shift skips both days, got %+v", n)
	}
	if n := r.NextFor(bob, at(t, loc, "2026-12-28 10:00"), loc); n == nil || n.Date != tue {
		t.Fatalf("Bob's next shift is the one he took over, got %+v", n)
	}
	if n := r.NextFor(bob, at(t, loc, "2026-12-29 15:00"), loc); n != nil {
		t.Fatalf("Bob has nothing after it, got %+v", n)
	}
	gaps := r.Gaps(mon, 3, at(t, loc, "2026-12-28 10:00"), loc, func(uuid.UUID) bool { return true })
	if len(gaps) != 1 || gaps[0].Date != mon || gaps[0].Assigned != 0 {
		t.Fatalf("only the day off is a gap, got %+v", gaps)
	}
}

func TestOverlap(t *testing.T) {
	jane, bob := uuid.New(), uuid.New()
	evening, morning, early := tmpl("Evening", 18, 2), tmpl("Morning", 8, 18), tmpl("Early", 1, 6)
	all := []ShiftTemplate{evening, morning, early}
	from := Day("2026-12-28")
	check := func(name string, want bool, exc []ShiftException, as ...ShiftAssignment) {
		t.Helper()
		got := NewRoster(all, as, exc).Overlap(jane, from)
		if (got != nil) != want {
			t.Errorf("%s: overlap=%+v, want %v", name, got, want)
		}
	}
	check("back to back", false, nil,
		assign(jane, morning, from, nil, 1), assign(jane, evening, from, nil, 1))
	check("overnight into the next morning", true, nil,
		assign(jane, evening, from, nil, 1), assign(jane, early, from, nil, 2))
	check("Sunday night into Monday", true, nil,
		assign(jane, evening, from, nil, 7), assign(jane, early, from, nil, 1))
	check("same shift twice", true, nil,
		assign(jane, morning, from, nil, 1), assign(jane, morning, "2027-01-04", day("2027-01-04"), 1))
	check("other person", false, nil,
		assign(jane, morning, from, nil, 1), assign(bob, morning, from, nil, 1))
	check("ranges that never meet", false, nil,
		assign(jane, morning, from, day("2027-01-10"), 1), assign(jane, morning, "2027-01-11", nil, 1))
	check("far future", true, nil,
		assign(jane, morning, from, nil, 3), assign(jane, morning, "2027-11-01", nil, 3))
	check("already running from the night before", true, nil,
		assign(jane, evening, "2026-12-27", day("2026-12-27"), 7), assign(jane, early, from, day(from), 1))

	a, b := assign(jane, morning, from, nil, 1), assign(bob, morning, from, nil, 1)
	check("swap onto a day already worked", true,
		[]ShiftException{{AssignmentID: b.ID, Date: from, Kind: ShiftSwap, ReplacementUserID: &jane}}, a, b)
	check("exchange of the same day", false, []ShiftException{
		{AssignmentID: b.ID, Date: from, Kind: ShiftSwap, ReplacementUserID: &jane},
		{AssignmentID: a.ID, Date: from, Kind: ShiftSwap, ReplacementUserID: &bob},
	}, a, b)
}

func TestPlanShiftSync(t *testing.T) {
	loc := zone(t, "Africa/Kigali")
	jane := uuid.New()
	evening := tmpl("Evening", 18, 2)
	a := assign(jane, evening, "2026-12-01", nil, 1, 2, 3, 4, 5, 6, 7)
	r := NewRoster([]ShiftTemplate{evening}, []ShiftAssignment{a}, nil)
	p := ShiftPerson{ID: jane, Status: UserActive, TakesOrders: true}
	run := func(r Roster, when string, p ShiftPerson, recs ...ShiftAttendance) ShiftSync {
		return PlanShiftSync(at(t, loc, when), r, loc, map[uuid.UUID]ShiftPerson{jane: p}, recs)
	}
	set := func(p ShiftPerson, on bool, when string) ShiftPerson {
		v := at(t, loc, when)
		p.Available, p.AvailableAt = on, &v
		return p
	}

	if s := run(r, "2026-12-28 17:59", p); len(s.Open) != 0 || len(s.Availability) != 0 {
		t.Fatalf("nothing happens before the start, got %+v", s)
	}
	// Late tick: the server was down at 18:00.
	s := run(r, "2026-12-28 18:20", set(p, false, "2026-12-28 10:00"))
	if len(s.Open) != 1 || !s.Availability[jane] {
		t.Fatalf("a missed start must be caught up, got %+v", s)
	}
	rec := s.Open[0]
	if !rec.ClockedInAt.Equal(at(t, loc, "2026-12-28 18:00")) {
		t.Fatalf("clock-in must be the scheduled start, got %s", rec.ClockedInAt)
	}
	// Second run, and a manual switch-off in the middle, change nothing.
	if s := run(r, "2026-12-28 21:00", set(p, false, "2026-12-28 20:00"), rec); len(s.Open)+len(s.Update)+len(s.Availability) != 0 {
		t.Fatalf("mid-shift choices must be respected, got %+v", s)
	}
	// Normal end, and an early leave.
	s = run(r, "2026-12-29 02:00", set(p, true, "2026-12-28 18:20"), rec)
	if len(s.Update) != 1 || s.Update[0].CloseReason != CloseEnded || !s.Update[0].ClockedOutAt.Equal(at(t, loc, "2026-12-29 02:00")) {
		t.Fatalf("shift must end at 02:00, got %+v", s)
	}
	if on, ok := s.Availability[jane]; !ok || on {
		t.Fatal("the end must switch her off")
	}
	ended := s.Update[0]
	// Suspended mid-shift: taken off, not "left early", so they can come back.
	gone := set(p, false, "2026-12-28 21:00")
	gone.Status = UserDisabled
	s = run(r, "2026-12-28 21:00", gone, rec)
	if s.Update[0].CloseReason != CloseRemoved {
		t.Fatalf("losing access must close the shift as removed, got %+v", s)
	}
	s = run(r, "2026-12-28 21:30", set(p, false, "2026-12-28 21:00"), s.Update[0])
	if len(s.Update) != 1 || s.Update[0].ClockedOutAt != nil || !s.Availability[jane] {
		t.Fatalf("they must be put back on once reinstated, got %+v", s)
	}
	s = run(r, "2026-12-29 02:00", set(p, false, "2026-12-28 23:00"), rec)
	if s.Update[0].CloseReason != CloseLeftEarly || !s.Update[0].ClockedOutAt.Equal(at(t, loc, "2026-12-28 23:00")) {
		t.Fatalf("leaving at 23:00 must be recorded, got %+v", s.Update)
	}
	// Extra cover switched on by hand after the end stays on.
	if s = run(r, "2026-12-29 02:10", set(p, true, "2026-12-29 02:05"), rec); len(s.Availability) != 0 {
		t.Fatalf("a choice made after the end must be respected, got %+v", s.Availability)
	}
	if s = run(r, "2026-12-29 02:10", p, ended); len(s.Open)+len(s.Update) != 0 {
		t.Fatal("a finished shift must not start again")
	}

	// Disabled, not a waiter, day off in the middle, then put back.
	off := p
	off.Status = UserDisabled
	if s = run(r, "2026-12-28 19:00", off); len(s.Open) != 0 {
		t.Fatal("disabled staff never activate")
	}
	cook := p
	cook.TakesOrders = false
	if s = run(r, "2026-12-28 19:00", cook); len(s.Open) != 1 || len(s.Availability) != 0 {
		t.Fatal("a cook's shift is recorded but takes no orders")
	}
	dayOff := NewRoster([]ShiftTemplate{evening}, []ShiftAssignment{a},
		[]ShiftException{{ID: uuid.New(), AssignmentID: a.ID, Date: "2026-12-28", Kind: ShiftOff}})
	s = run(dayOff, "2026-12-28 19:00", set(p, true, "2026-12-28 18:00"), rec)
	if len(s.Update) != 1 || s.Update[0].CloseReason != CloseRemoved || s.Availability[jane] {
		t.Fatalf("a day off given mid-shift ends it now, got %+v", s)
	}
	s = run(r, "2026-12-28 19:30", set(p, false, "2026-12-28 19:00"), s.Update[0])
	if len(s.Update) != 1 || s.Update[0].ClockedOutAt != nil || !s.Availability[jane] {
		t.Fatalf("taking the day off back resumes the shift, got %+v", s)
	}

	// A shift added halfway through counts from then.
	added := a
	added.CreatedAt = at(t, loc, "2026-12-28 20:15")
	s = run(NewRoster([]ShiftTemplate{evening}, []ShiftAssignment{added}, nil), "2026-12-28 20:15", p)
	if !s.Open[0].ClockedInAt.Equal(added.CreatedAt) {
		t.Fatalf("clock-in must not predate the assignment, got %s", s.Open[0].ClockedInAt)
	}
}

func TestPlanShiftSyncBackToBack(t *testing.T) {
	loc := zone(t, "Africa/Kigali")
	jane := uuid.New()
	first, second := tmpl("First", 8, 14), tmpl("Second", 14, 20)
	r := NewRoster([]ShiftTemplate{first, second}, []ShiftAssignment{
		assign(jane, first, "2026-12-28", nil, 1), assign(jane, second, "2026-12-28", nil, 1),
	}, nil)
	sent := at(t, loc, "2026-12-28 12:00")
	p := ShiftPerson{ID: jane, Status: UserActive, TakesOrders: true}
	rec := PlanShiftSync(at(t, loc, "2026-12-28 08:00"), r, loc, map[uuid.UUID]ShiftPerson{jane: p}, nil).Open[0]
	p.AvailableAt = &sent // sent home from the first shift
	s := PlanShiftSync(at(t, loc, "2026-12-28 14:00"), r, loc, map[uuid.UUID]ShiftPerson{jane: p}, []ShiftAttendance{rec})
	if len(s.Open) != 1 || len(s.Update) != 1 || !s.Availability[jane] {
		t.Fatalf("the second shift must start as the first ends, got %+v", s)
	}
}
