package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/notification"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// Limits that keep a roster sane and its overlap checks quick.
const (
	maxPlanAheadDays = 365 // furthest a shift may start from today
	maxPatternDays   = 730 // furthest a pattern may end from today
	maxAttendanceDay = 366 // widest attendance report
)

type entitlementSource interface {
	Resolve(ctx context.Context, venueID uuid.UUID) (domain.Entitlements, error)
}

// ShiftDeps are the collaborators of ShiftService.
type ShiftDeps struct {
	Shifts       repository.ShiftRepository
	Waiters      repository.WaiterRepository
	Venues       repository.VenueRepository
	Entitlements entitlementSource
	Notifier     notification.Notifier
	Tx           repository.Tx
	Now          func() time.Time // time.Now when nil
}

// ShiftService manages a venue's roster and turns it into who is on shift.
//
// Every edit runs under a per-venue lock with the whole roster loaded, is
// checked for double bookings in memory, and is followed by an immediate sync so
// a change to a running shift takes effect at once.
type ShiftService struct{ ShiftDeps }

// NewShiftService constructs a ShiftService.
func NewShiftService(d ShiftDeps) *ShiftService {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &ShiftService{d}
}

// rosterState is one venue's roster in memory.
type rosterState struct {
	domain.Roster
	venueID uuid.UUID
	zone    string
	loc     *time.Location
	now     time.Time
	today   domain.Day
	list    []domain.ShiftTemplate
	people  []domain.ShiftPerson
	byID    map[uuid.UUID]domain.ShiftPerson
}

// load reads the roster from two days ago, or from an earlier date when given.
// Two days covers a shift that started yesterday and is still running.
func (s *ShiftService) load(ctx context.Context, venueID uuid.UUID, from domain.Day) (*rosterState, error) {
	st := &rosterState{venueID: venueID, now: s.Now(), byID: map[uuid.UUID]domain.ShiftPerson{}}
	var err error
	if st.zone, err = s.Shifts.Timezone(ctx, venueID); err != nil {
		return nil, err
	}
	if st.loc, err = domain.LoadZone(st.zone); err != nil {
		return nil, err
	}
	st.today = domain.DayOf(st.now, st.loc)
	if first := st.today.Add(-2); from == "" || from > first {
		from = first
	}
	if st.list, err = s.Shifts.ListTemplates(ctx, venueID); err != nil {
		return nil, err
	}
	assignments, err := s.Shifts.ListAssignments(ctx, venueID, from)
	if err != nil {
		return nil, err
	}
	exceptions, err := s.Shifts.ListExceptions(ctx, venueID, from)
	if err != nil {
		return nil, err
	}
	if st.people, err = s.Shifts.ListPeople(ctx, venueID); err != nil {
		return nil, err
	}
	for _, p := range st.people {
		st.byID[p.ID] = p
	}
	st.Roster = domain.NewRoster(st.list, assignments, exceptions)
	return st, nil
}

func (st *rosterState) works(user uuid.UUID) bool {
	p, ok := st.byID[user]
	return ok && p.Status != domain.UserDisabled
}

// person finds somebody who can be put on the roster.
func (st *rosterState) person(id uuid.UUID) (domain.ShiftPerson, error) {
	p, ok := st.byID[id]
	if !ok {
		return p, domain.ErrNotFound
	}
	if p.Status == domain.UserDisabled {
		return p, fmt.Errorf("%w: %s is suspended and cannot be given shifts", domain.ErrInvalidInput, p.Name())
	}
	return p, nil
}

func (st *rosterState) template(id uuid.UUID) (domain.ShiftTemplate, error) {
	t, ok := st.Templates[id]
	if !ok || t.IsDeleted() {
		return t, domain.ErrNotFound
	}
	return t, nil
}

// noOverlap reports a double booking in words.
func (st *rosterState) noOverlap(user uuid.UUID) error {
	o := st.Overlap(user, st.today.Add(-1))
	if o == nil {
		return nil
	}
	return fmt.Errorf("%w: %s would be booked twice: %s on %s and %s on %s overlap",
		domain.ErrConflict, st.byID[user].Name(), o.First, dayText(o.FirstDate), o.Second, dayText(o.SecondDate))
}

// notices holds one message per person, however many rows an edit touched.
type notices map[uuid.UUID]string

func (n notices) add(user uuid.UUID, text string) {
	if had := n[user]; had != "" && had != text {
		text = had + " " + text
	}
	n[user] = text
}

// edit runs fn on the locked roster, then tells the people affected and applies
// the result to who is on shift now.
func (s *ShiftService) edit(ctx context.Context, venueID, actorID uuid.UUID, from domain.Day, fn func(context.Context, *rosterState) (notices, error)) error {
	on, err := s.enabled(ctx, venueID)
	if err != nil {
		return err
	}
	if !on {
		return domain.ErrModuleDisabled
	}
	var tell notices
	err = s.Tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.Shifts.Lock(ctx, venueID); err != nil {
			return err
		}
		st, err := s.load(ctx, venueID, from)
		if err != nil {
			return err
		}
		if tell, err = fn(ctx, st); err != nil {
			return err
		}
		return s.sync(ctx, venueID)
	})
	if err != nil {
		return err
	}
	link := "/shifts/mine"
	for user, text := range tell {
		if user == actorID {
			continue
		}
		_ = s.Notifier.Notify(ctx, notification.Request{ // failures are logged by the dispatcher
			VenueID: &venueID, UserID: &user,
			Channels: []domain.NotificationChannel{domain.ChannelInApp},
			Subject:  "Your shifts changed", Body: text, Template: "shift_change", WebLink: &link,
		})
	}
	return nil
}

func (s *ShiftService) enabled(ctx context.Context, venueID uuid.UUID) (bool, error) {
	v, err := s.Venues.GetByID(ctx, venueID)
	if err != nil {
		return false, err
	}
	ent, err := s.Entitlements.Resolve(ctx, venueID)
	if err != nil {
		return false, err
	}
	return v.Status == domain.VenueActive && domain.FeatureOn(ent, *v, domain.FeatureShifts), nil
}

// --- activation ---

// RunSync brings every venue that uses shifts up to date. The scheduler calls it
// each minute. One venue failing does not stop the others.
func (s *ShiftService) RunSync(ctx context.Context) error {
	venues, err := s.Shifts.VenuesSwitchedOn(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for _, id := range venues {
		if err := s.SyncVenue(ctx, id); err != nil {
			failed = append(failed, fmt.Errorf("venue %s: %w", id, err))
		}
	}
	return errors.Join(failed...)
}

// SyncVenue starts and ends the shifts due now. It does nothing for a venue
// without the feature.
func (s *ShiftService) SyncVenue(ctx context.Context, venueID uuid.UUID) error {
	on, err := s.enabled(ctx, venueID)
	if err != nil || !on {
		return err
	}
	return s.Tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.Shifts.Lock(ctx, venueID); err != nil {
			return err
		}
		return s.sync(ctx, venueID)
	})
}

func (s *ShiftService) sync(ctx context.Context, venueID uuid.UUID) error {
	st, err := s.load(ctx, venueID, "")
	if err != nil {
		return err
	}
	records, err := s.Shifts.AttendanceToSync(ctx, venueID, st.today.Add(-2))
	if err != nil {
		return err
	}
	plan := domain.PlanShiftSync(st.now, st.Roster, st.loc, st.byID, records)
	for i := range plan.Update {
		if err := s.Shifts.UpdateAttendance(ctx, &plan.Update[i]); err != nil {
			return err
		}
	}
	for i := range plan.Open {
		plan.Open[i].VenueID = venueID
		if err := s.Shifts.CreateAttendance(ctx, &plan.Open[i]); err != nil {
			return err
		}
	}
	for user, on := range plan.Availability {
		if err := s.Waiters.SetAvailability(ctx, venueID, user, on); err != nil {
			return err
		}
	}
	return nil
}

// --- settings and templates ---

// SetTimezone changes the clock shift times are read on.
func (s *ShiftService) SetTimezone(ctx context.Context, venueID, actorID uuid.UUID, name string) error {
	if _, err := domain.LoadZone(name); err != nil {
		return err
	}
	return s.edit(ctx, venueID, actorID, "", func(ctx context.Context, _ *rosterState) (notices, error) {
		return nil, s.Shifts.SetTimezone(ctx, venueID, name)
	})
}

// TemplateInput is the editable part of a shift.
type TemplateInput struct {
	Name         string
	StartMinute  int
	EndMinute    int
	Color        string
	Days         []int
	BreakMinutes int
	MinStaff     int
	TakesOrders  bool
}

func (in TemplateInput) apply(t *domain.ShiftTemplate) error {
	bad := func(msg string) error { return fmt.Errorf("%w: %s", domain.ErrInvalidInput, msg) }
	name := strings.TrimSpace(in.Name)
	days := slices.Clone(in.Days)
	slices.Sort(days)
	days = slices.Compact(days)
	switch {
	case name == "":
		return bad("give the shift a name")
	case in.StartMinute < 0 || in.StartMinute >= 24*60 || in.EndMinute < 0 || in.EndMinute >= 24*60:
		return bad("shift times must be within a day")
	case in.StartMinute == in.EndMinute:
		return bad("a shift cannot start and end at the same time")
	case !slices.Contains(domain.ShiftColors, in.Color):
		return bad("choose one of the shift colours")
	case !validDays(days):
		return bad("choose at least one day of the week")
	case in.MinStaff < 0 || in.MinStaff > 100:
		return bad("people needed must be between 0 and 100")
	}
	t.Name, t.StartMinute, t.EndMinute, t.Color, t.Days = name, in.StartMinute, in.EndMinute, in.Color, days
	t.BreakMinutes, t.MinStaff, t.TakesOrders = in.BreakMinutes, in.MinStaff, in.TakesOrders
	if in.BreakMinutes < 0 || in.BreakMinutes >= t.Length() {
		return bad("the break must be shorter than the shift")
	}
	return nil
}

func validDays(days []int) bool {
	return len(days) > 0 && !slices.ContainsFunc(days, func(d int) bool { return d < 1 || d > 7 })
}

func nameTaken(err error, name string) error {
	if errors.Is(err, domain.ErrConflict) {
		return fmt.Errorf("%w: you already have a shift called %s", domain.ErrConflict, name)
	}
	return err
}

// CreateTemplate adds a shift.
func (s *ShiftService) CreateTemplate(ctx context.Context, venueID, actorID uuid.UUID, in TemplateInput) (*domain.ShiftTemplate, error) {
	now := s.Now().UTC()
	t := &domain.ShiftTemplate{
		BaseEntity: domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:    venueID, TimesChangedAt: now,
	}
	if err := in.apply(t); err != nil {
		return nil, err
	}
	err := s.edit(ctx, venueID, actorID, "", func(ctx context.Context, _ *rosterState) (notices, error) {
		return nil, nameTaken(s.Shifts.CreateTemplate(ctx, t), t.Name)
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// UpdateTemplate edits a shift for everybody on it, from now on. New times are
// refused if they would book anybody twice.
func (s *ShiftService) UpdateTemplate(ctx context.Context, venueID, actorID, id uuid.UUID, in TemplateInput) (*domain.ShiftTemplate, error) {
	var t domain.ShiftTemplate
	err := s.edit(ctx, venueID, actorID, "", func(ctx context.Context, st *rosterState) (notices, error) {
		var err error
		if t, err = st.template(id); err != nil {
			return nil, err
		}
		oldStart, oldEnd := t.StartMinute, t.EndMinute
		if err := in.apply(&t); err != nil {
			return nil, err
		}
		tell := notices{}
		if t.StartMinute != oldStart || t.EndMinute != oldEnd {
			t.TimesChangedAt = st.now.UTC()
			st.Templates[id] = t
			for _, user := range st.affected(id) {
				if err := st.noOverlap(user); err != nil {
					return nil, err
				}
				tell.add(user, fmt.Sprintf("%s now runs %s.", t.Name, hoursText(t)))
			}
		}
		return tell, nameTaken(s.Shifts.UpdateTemplate(ctx, &t), t.Name)
	})
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// affected lists everyone with a shift on the template that is not over.
func (st *rosterState) affected(template uuid.UUID) []uuid.UUID {
	var out []uuid.UUID
	add := func(user uuid.UUID) {
		if st.works(user) && !slices.Contains(out, user) {
			out = append(out, user)
		}
	}
	for _, a := range st.Assignments {
		if a.TemplateID != template || (a.EndDate != nil && *a.EndDate < st.today.Add(-1)) {
			continue
		}
		add(a.UserID)
		for _, e := range st.Exceptions() {
			if e.AssignmentID == a.ID && e.ReplacementUserID != nil && e.Date >= st.today.Add(-1) {
				add(*e.ReplacementUserID)
			}
		}
	}
	return out
}

// DeleteTemplate removes a shift and everybody's future on it. A shift already
// running today is left to finish.
func (s *ShiftService) DeleteTemplate(ctx context.Context, venueID, actorID, id uuid.UUID) error {
	return s.edit(ctx, venueID, actorID, "", func(ctx context.Context, st *rosterState) (notices, error) {
		t, err := st.template(id)
		if err != nil {
			return nil, err
		}
		from := st.today
		if !st.today.At(t.StartMinute, st.loc).After(st.now) {
			from = from.Add(1)
		}
		tell := notices{}
		for _, user := range st.affected(id) {
			tell.add(user, fmt.Sprintf("The %s shift is no longer on the roster.", t.Name))
		}
		for _, a := range st.Assignments {
			if a.TemplateID == id {
				if err := s.cut(ctx, a, from); err != nil {
					return nil, err
				}
			}
		}
		return tell, s.Shifts.DeleteTemplate(ctx, venueID, id)
	})
}

// cut ends an assignment so that from is the first day no longer worked.
func (s *ShiftService) cut(ctx context.Context, a domain.ShiftAssignment, from domain.Day) error {
	switch {
	case a.EndDate != nil && *a.EndDate < from:
		return nil
	case from <= a.StartDate:
		return s.Shifts.DeleteAssignment(ctx, a.VenueID, a.ID)
	default:
		return s.Shifts.EndAssignment(ctx, a.VenueID, a.ID, from.Add(-1))
	}
}

// --- assignments ---

// AssignShiftInput puts people on a shift: every listed weekday from StartDate to
// EndDate, or just on Dates when any are given.
type AssignShiftInput struct {
	UserIDs    []uuid.UUID
	TemplateID uuid.UUID
	Days       []int
	StartDate  domain.Day
	EndDate    *domain.Day
	Dates      []domain.Day
}

// Assign saves everything or nothing and returns how many people it changed.
func (s *ShiftService) Assign(ctx context.Context, venueID, actorID uuid.UUID, in AssignShiftInput) (int, error) {
	in.UserIDs = uniqueIDs(in.UserIDs)
	err := s.edit(ctx, venueID, actorID, "", func(ctx context.Context, st *rosterState) (notices, error) {
		t, err := st.template(in.TemplateID)
		if err != nil {
			return nil, err
		}
		spans, when, err := in.spans(st, t)
		if err != nil {
			return nil, err
		}
		tell := notices{}
		for _, user := range in.UserIDs {
			if _, err := st.person(user); err != nil {
				return nil, err
			}
			for _, span := range spans {
				a := span
				a.BaseEntity = domain.BaseEntity{ID: uuid.New(), CreatedAt: st.now.UTC(), UpdatedAt: st.now.UTC()}
				a.VenueID, a.UserID, a.TemplateID, a.CreatedBy = venueID, user, t.ID, &actorID
				st.Assignments = append(st.Assignments, a)
				if err := s.Shifts.CreateAssignment(ctx, &a); err != nil {
					return nil, err
				}
			}
			if err := st.noOverlap(user); err != nil {
				return nil, err
			}
			tell.add(user, fmt.Sprintf("You work %s, %s, %s.", t.Name, hoursText(t), when))
		}
		return tell, nil
	})
	return len(in.UserIDs), err
}

// spans validates the dates and returns the rows to create for each person,
// with a description of them.
func (in AssignShiftInput) spans(st *rosterState, t domain.ShiftTemplate) ([]domain.ShiftAssignment, string, error) {
	bad := func(format string, args ...any) ([]domain.ShiftAssignment, string, error) {
		return nil, "", fmt.Errorf("%w: "+format, append([]any{domain.ErrInvalidInput}, args...)...)
	}
	last := st.today.Add(maxPlanAheadDays)
	if len(in.Dates) > 0 {
		dates := slices.Clone(in.Dates)
		slices.Sort(dates)
		dates = slices.Compact(dates)
		var spans []domain.ShiftAssignment
		var names []string
		for _, d := range dates {
			if d > last {
				return bad("shifts can be planned up to a year ahead")
			}
			if st.over(t, d) {
				return bad("%s on %s is already over", t.Name, dayText(d))
			}
			spans = append(spans, domain.ShiftAssignment{Days: []int{d.Weekday()}, StartDate: d, EndDate: &d})
			names = append(names, dayText(d))
		}
		if len(names) > 4 {
			return spans, fmt.Sprintf("on %d days from %s", len(names), names[0]), nil
		}
		return spans, "on " + strings.Join(names, ", "), nil
	}

	days := slices.Clone(in.Days)
	slices.Sort(days)
	days = slices.Compact(days)
	switch {
	case !validDays(days):
		return bad("choose at least one day of the week")
	case in.StartDate < st.today:
		return bad("the first day cannot be in the past")
	case in.StartDate > last:
		return bad("shifts can be planned up to a year ahead")
	case in.EndDate != nil && *in.EndDate < in.StartDate:
		return bad("the last day must be on or after the first day")
	case in.EndDate != nil && *in.EndDate > st.today.Add(maxPatternDays):
		return bad("the last day can be at most two years away. Leave it empty to keep repeating")
	}
	a := domain.ShiftAssignment{Days: days, StartDate: in.StartDate, EndDate: in.EndDate}
	first := in.StartDate
	for i := 0; i < 7 && !a.Covers(first); i++ {
		first = first.Add(1)
	}
	if !a.Covers(first) {
		return bad("none of the chosen days fall between those dates")
	}
	names := make([]string, len(days))
	for i, d := range days {
		names[i] = weekdayNames[d-1]
	}
	when := "every " + strings.Join(names, ", ")
	if len(days) == 7 {
		when = "every day"
	}
	when += " from " + dayText(first)
	if in.EndDate != nil {
		when += " until " + dayText(*in.EndDate)
	}
	return []domain.ShiftAssignment{a}, when, nil
}

// over reports whether the shift that starts on d has already ended.
func (st *rosterState) over(t domain.ShiftTemplate, d domain.Day) bool {
	a := domain.ShiftAssignment{TemplateID: t.ID, Days: []int{d.Weekday()}, StartDate: d, EndDate: &d}
	o, ok := st.OccurrenceOn(a, d, st.loc)
	return !ok || !o.EndAt.After(st.now)
}

// Unassign takes a person off an assignment from a date on. Earlier days stay
// as they were.
func (s *ShiftService) Unassign(ctx context.Context, venueID, actorID, id uuid.UUID, from domain.Day) error {
	return s.edit(ctx, venueID, actorID, "", func(ctx context.Context, st *rosterState) (notices, error) {
		a, ok := st.Assignment(id)
		if !ok {
			return nil, domain.ErrNotFound
		}
		t := st.Templates[a.TemplateID]
		from = max(from, st.today.Add(-2)) // anything older is over
		for from <= st.today && st.over(t, from) {
			from = from.Add(1)
		}
		if a.EndDate != nil && *a.EndDate < from {
			return nil, fmt.Errorf("%w: this shift already ends before %s", domain.ErrInvalidInput, dayText(from))
		}
		tell := notices{}
		if st.works(a.UserID) {
			when := "from " + dayText(max(from, a.StartDate))
			if a.OneOff() {
				when = "on " + dayText(a.StartDate)
			}
			tell.add(a.UserID, fmt.Sprintf("You no longer work %s %s.", t.Name, when))
		}
		for _, e := range st.Exceptions() {
			if e.AssignmentID == a.ID && e.Date >= from && e.ReplacementUserID != nil {
				tell.add(*e.ReplacementUserID, fmt.Sprintf("You no longer work %s on %s.", t.Name, dayText(e.Date)))
			}
		}
		return tell, s.cut(ctx, a, from)
	})
}

// ExceptionInput changes one day of one assignment. For a swap UserID takes the
// shift; InReturn optionally names one of their shifts the first person takes.
type ExceptionInput struct {
	AssignmentID uuid.UUID
	Date         domain.Day
	Kind         domain.ShiftExceptionKind
	UserID       uuid.UUID
	Note         string
	InReturn     *ShiftDayRef
}

// ShiftDayRef names one day of one assignment.
type ShiftDayRef struct {
	AssignmentID uuid.UUID
	Date         domain.Day
}

// find returns the assignment and template behind a day that is not over.
func (st *rosterState) find(ref ShiftDayRef) (domain.ShiftAssignment, domain.ShiftTemplate, error) {
	a, ok := st.Assignment(ref.AssignmentID)
	if !ok || !a.Covers(ref.Date) {
		return a, domain.ShiftTemplate{}, domain.ErrNotFound
	}
	t := st.Templates[a.TemplateID]
	if st.over(t, ref.Date) {
		return a, t, fmt.Errorf("%w: %s on %s is already over", domain.ErrInvalidInput, t.Name, dayText(ref.Date))
	}
	return a, t, nil
}

// SetException gives a day off or hands the shift to somebody else.
func (s *ShiftService) SetException(ctx context.Context, venueID, actorID uuid.UUID, in ExceptionInput) error {
	return s.edit(ctx, venueID, actorID, "", func(ctx context.Context, st *rosterState) (notices, error) {
		ref := ShiftDayRef{in.AssignmentID, in.Date}
		a, t, err := st.find(ref)
		if err != nil {
			return nil, err
		}
		tell := notices{}
		giver, worked := st.Worker(a, in.Date)
		on := fmt.Sprintf("%s on %s", t.Name, dayText(in.Date))

		if in.Kind == domain.ShiftOff {
			if in.InReturn != nil {
				return nil, fmt.Errorf("%w: a day off is not an exchange", domain.ErrInvalidInput)
			}
			if worked && st.works(giver) {
				tell.add(giver, fmt.Sprintf("You have a day off: %s is cancelled for you.", on))
			}
			return tell, s.putWorker(ctx, st, a, in.Date, uuid.Nil, actorID, in.Note)
		}

		taker, err := st.person(in.UserID)
		if err != nil {
			return nil, err
		}
		if worked && giver == taker.ID {
			return nil, fmt.Errorf("%w: %s already works that shift", domain.ErrInvalidInput, taker.Name())
		}
		if err := s.putWorker(ctx, st, a, in.Date, taker.ID, actorID, in.Note); err != nil {
			return nil, err
		}
		tell.add(taker.ID, fmt.Sprintf("You now work %s, %s.", on, hoursText(t)))
		if worked && st.works(giver) {
			tell.add(giver, fmt.Sprintf("%s takes %s for you.", taker.Name(), on))
		}

		if in.InReturn != nil {
			b, bt, err := st.find(*in.InReturn)
			if err != nil {
				return nil, err
			}
			if who, ok := st.Worker(b, in.InReturn.Date); !ok || who != taker.ID || *in.InReturn == ref {
				return nil, fmt.Errorf("%w: %s does not work the shift you want in return", domain.ErrInvalidInput, taker.Name())
			}
			if !worked {
				return nil, fmt.Errorf("%w: nobody works %s, so there is nothing to exchange", domain.ErrInvalidInput, on)
			}
			back, err := st.person(giver)
			if err != nil {
				return nil, err
			}
			if err := s.putWorker(ctx, st, b, in.InReturn.Date, back.ID, actorID, in.Note); err != nil {
				return nil, err
			}
			onBack := fmt.Sprintf("%s on %s", bt.Name, dayText(in.InReturn.Date))
			tell.add(back.ID, fmt.Sprintf("In return you work %s, %s.", onBack, hoursText(bt)))
			tell.add(taker.ID, fmt.Sprintf("%s takes %s for you.", back.Name(), onBack))
			if err := st.noOverlap(back.ID); err != nil {
				return nil, err
			}
		}
		return tell, st.noOverlap(taker.ID)
	})
}

// ClearException puts a day back to what the pattern says.
func (s *ShiftService) ClearException(ctx context.Context, venueID, actorID uuid.UUID, ref ShiftDayRef) error {
	return s.edit(ctx, venueID, actorID, "", func(ctx context.Context, st *rosterState) (notices, error) {
		a, t, err := st.find(ref)
		if err != nil {
			return nil, err
		}
		if _, ok := st.Exception(a.ID, ref.Date); !ok {
			return nil, domain.ErrNotFound
		}
		tell := notices{}
		on := fmt.Sprintf("%s on %s", t.Name, dayText(ref.Date))
		if who, ok := st.Worker(a, ref.Date); ok && st.works(who) {
			tell.add(who, fmt.Sprintf("You no longer work %s.", on))
		}
		if err := s.putWorker(ctx, st, a, ref.Date, a.UserID, actorID, ""); err != nil {
			return nil, err
		}
		if st.works(a.UserID) {
			tell.add(a.UserID, fmt.Sprintf("You work %s again, %s.", on, hoursText(t)))
		}
		return tell, st.noOverlap(a.UserID)
	})
}

// putWorker decides who works one day, in the database and in memory. Nil means
// nobody; the assigned person means no exception is needed.
func (s *ShiftService) putWorker(ctx context.Context, st *rosterState, a domain.ShiftAssignment, d domain.Day, user, actorID uuid.UUID, note string) error {
	if user == a.UserID {
		if _, ok := st.Exception(a.ID, d); !ok {
			return nil
		}
		st.ClearException(a.ID, d)
		return s.Shifts.DeleteException(ctx, a.VenueID, a.ID, d)
	}
	e := domain.ShiftException{
		ID: uuid.New(), VenueID: a.VenueID, AssignmentID: a.ID, Date: d, Kind: domain.ShiftOff,
		Note: strings.TrimSpace(note), CreatedBy: &actorID, CreatedAt: st.now.UTC(),
	}
	if user != uuid.Nil {
		e.Kind, e.ReplacementUserID = domain.ShiftSwap, &user
	}
	st.SetException(e)
	return s.Shifts.PutException(ctx, &e)
}

// CopySkip is a shift copying a week left out, and why.
type CopySkip struct {
	UserID     uuid.UUID  `json:"user_id"`
	TemplateID uuid.UUID  `json:"template_id"`
	Date       domain.Day `json:"date"`
	Reason     string     `json:"reason"`
}

// CopyResult says what copying a week did.
type CopyResult struct {
	Created int        `json:"created"`
	Skipped []CopySkip `json:"skipped"`
}

// CopyWeek repeats one week's single-day shifts in another week. Weekly patterns
// already reach the target on their own, so they are not copied, and running it
// twice adds nothing.
func (s *ShiftService) CopyWeek(ctx context.Context, venueID, actorID uuid.UUID, from, to domain.Day) (*CopyResult, error) {
	from, to = from.Monday(), to.Monday()
	res := &CopyResult{Skipped: []CopySkip{}}
	err := s.edit(ctx, venueID, actorID, from, func(ctx context.Context, st *rosterState) (notices, error) {
		switch {
		case from == to:
			return nil, fmt.Errorf("%w: choose two different weeks", domain.ErrInvalidInput)
		case to < st.today.Monday():
			return nil, fmt.Errorf("%w: you cannot copy into a past week", domain.ErrInvalidInput)
		case to > st.today.Add(maxPlanAheadDays):
			return nil, fmt.Errorf("%w: shifts can be planned up to a year ahead", domain.ErrInvalidInput)
		}
		counts := map[uuid.UUID]int{}
		source := slices.Clone(st.Assignments)
		for i := range 7 {
			d, target := from.Add(i), to.Add(i)
			for _, a := range source {
				user, ok := st.Worker(a, d)
				if !ok || a.Covers(target) {
					continue
				}
				t := st.Templates[a.TemplateID]
				skip := func(reason string) {
					res.Skipped = append(res.Skipped, CopySkip{UserID: user, TemplateID: t.ID, Date: target, Reason: reason})
				}
				switch {
				case st.alreadyOn(user, t.ID, target):
					continue
				case !st.works(user):
					skip("no longer working here")
					continue
				case t.IsDeleted():
					skip("the shift was deleted")
					continue
				case st.over(t, target):
					skip("already over")
					continue
				}
				copied := domain.ShiftAssignment{
					BaseEntity: domain.BaseEntity{ID: uuid.New(), CreatedAt: st.now.UTC(), UpdatedAt: st.now.UTC()},
					VenueID:    venueID, UserID: user, TemplateID: t.ID, Days: []int{target.Weekday()},
					StartDate: target, EndDate: &target, CreatedBy: &actorID,
				}
				kept := st.Assignments
				st.Assignments = append(slices.Clone(kept), copied)
				if st.noOverlap(user) != nil {
					st.Assignments = kept
					skip("overlaps another shift")
					continue
				}
				if err := s.Shifts.CreateAssignment(ctx, &copied); err != nil {
					return nil, err
				}
				res.Created++
				counts[user]++
			}
		}
		tell := notices{}
		for user, n := range counts {
			tell.add(user, fmt.Sprintf("You have %s in the week of %s.", plural(n, "new shift"), dayText(to)))
		}
		return tell, nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (st *rosterState) alreadyOn(user, template uuid.UUID, d domain.Day) bool {
	return slices.ContainsFunc(st.Assignments, func(a domain.ShiftAssignment) bool {
		who, ok := st.Worker(a, d)
		return ok && who == user && a.TemplateID == template
	})
}

// --- views ---

// DayOff is a cancelled shift, with whose it was.
type DayOff struct {
	domain.ShiftException
	UserID     uuid.UUID `json:"user_id"`
	TemplateID uuid.UUID `json:"template_id"`
}

// RosterView is one week of the roster plus what is happening right now.
type RosterView struct {
	Enabled     bool                     `json:"enabled"`
	Timezone    string                   `json:"timezone"`
	Now         time.Time                `json:"now"`
	Today       domain.Day               `json:"today"`
	WeekStart   domain.Day               `json:"week_start"`
	Templates   []domain.ShiftTemplate   `json:"templates"`
	People      []domain.ShiftPerson     `json:"people"`
	Assignments []domain.ShiftAssignment `json:"assignments"`
	Occurrences []domain.ShiftOccurrence `json:"occurrences"`
	DaysOff     []DayOff                 `json:"days_off"`
	Gaps        []domain.CoverageGap     `json:"gaps"`
	OnNow       []domain.ShiftOccurrence `json:"on_now"`
	NextUp      []domain.ShiftOccurrence `json:"next_up"`
}

// Roster returns the week holding d, or the current week when d is empty.
func (s *ShiftService) Roster(ctx context.Context, venueID uuid.UUID, d domain.Day) (*RosterView, error) {
	on, err := s.enabled(ctx, venueID)
	if err != nil {
		return nil, err
	}
	from := domain.Day("")
	if d != "" {
		from = d.Monday()
	}
	st, err := s.load(ctx, venueID, from)
	if err != nil {
		return nil, err
	}
	if from == "" {
		from = st.today.Monday()
	}
	v := &RosterView{
		Enabled: on, Timezone: st.zone, Now: st.now.UTC(), Today: st.today, WeekStart: from,
		Templates: []domain.ShiftTemplate{}, People: st.people, Assignments: st.Assignments,
		Occurrences: []domain.ShiftOccurrence{}, DaysOff: []DayOff{},
		OnNow: st.known(st.OnNow(st.now, st.loc)), NextUp: []domain.ShiftOccurrence{},
	}
	for _, t := range st.list {
		if !t.IsDeleted() {
			v.Templates = append(v.Templates, t)
		}
	}
	for i := range 7 {
		day := from.Add(i)
		for _, a := range st.Assignments {
			if o, ok := st.OccurrenceOn(a, day, st.loc); ok {
				v.Occurrences = append(v.Occurrences, o)
			} else if e, off := st.Exception(a.ID, day); off && a.Covers(day) {
				if _, here := st.byID[a.UserID]; here {
					v.DaysOff = append(v.DaysOff, DayOff{e, a.UserID, a.TemplateID})
				}
			}
		}
	}
	v.Occurrences = st.known(v.Occurrences)
	v.Gaps = st.Gaps(from, 7, st.now, st.loc, st.works)
	for _, o := range st.known(st.Occurrences(st.now, st.now.AddDate(0, 0, 7), st.loc)) {
		if o.StartAt.After(st.now) && st.works(o.UserID) && len(v.NextUp) < 6 {
			v.NextUp = append(v.NextUp, o)
		}
	}
	return v, nil
}

// known drops the shifts of removed people.
func (st *rosterState) known(list []domain.ShiftOccurrence) []domain.ShiftOccurrence {
	return slices.DeleteFunc(list, func(o domain.ShiftOccurrence) bool {
		_, ok := st.byID[o.UserID]
		return !ok
	})
}

// PersonShifts is one person's own view of the roster.
type PersonShifts struct {
	Enabled  bool                    `json:"enabled"`
	Timezone string                  `json:"timezone"`
	Now      time.Time               `json:"now"`
	Today    domain.Day              `json:"today"`
	OnNow    *domain.ShiftOccurrence `json:"on_now"`
	Next     *domain.ShiftOccurrence `json:"next"`
	// Upcoming covers four weeks, a running shift included.
	Upcoming []domain.ShiftOccurrence `json:"upcoming"`
	// Worked covers the last 30 days, newest first.
	Worked []domain.ShiftAttendance `json:"worked"`
}

// ForPerson returns a staff member's shifts. With the feature off it says so and
// returns nothing else.
func (s *ShiftService) ForPerson(ctx context.Context, venueID, userID uuid.UUID) (*PersonShifts, error) {
	on, err := s.enabled(ctx, venueID)
	if err != nil {
		return nil, err
	}
	st, err := s.load(ctx, venueID, "")
	if err != nil {
		return nil, err
	}
	if _, ok := st.byID[userID]; !ok {
		return nil, domain.ErrNotFound
	}
	v := &PersonShifts{
		Enabled: on, Timezone: st.zone, Now: st.now.UTC(), Today: st.today,
		Upcoming: []domain.ShiftOccurrence{}, Worked: []domain.ShiftAttendance{},
	}
	if !on {
		return v, nil
	}
	for _, o := range st.Occurrences(st.now, st.now.AddDate(0, 0, 28), st.loc) {
		if o.UserID != userID {
			continue
		}
		v.Upcoming = append(v.Upcoming, o)
		if !o.StartAt.After(st.now) {
			v.OnNow = &o
		}
	}
	v.Next = st.NextFor(userID, st.now, st.loc)
	v.Worked, err = s.Shifts.ListAttendance(ctx, venueID, st.today.Add(-30), st.today, &userID)
	return v, err
}

// Attendance lists who worked between two dates, the last 30 days by default.
func (s *ShiftService) Attendance(ctx context.Context, venueID uuid.UUID, from, to domain.Day) ([]domain.ShiftAttendance, error) {
	zone, err := s.Shifts.Timezone(ctx, venueID)
	if err != nil {
		return nil, err
	}
	loc, err := domain.LoadZone(zone)
	if err != nil {
		return nil, err
	}
	if to == "" {
		to = domain.DayOf(s.Now(), loc)
	}
	if from == "" {
		from = to.Add(-30)
	}
	if from > to || from.Add(maxAttendanceDay) < to {
		return nil, fmt.Errorf("%w: choose a range of up to a year", domain.ErrInvalidInput)
	}
	return s.Shifts.ListAttendance(ctx, venueID, from, to, nil)
}

// --- wording ---

var weekdayNames = [7]string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

func dayText(d domain.Day) string {
	t, err := time.Parse("2006-01-02", string(d))
	if err != nil {
		return string(d)
	}
	return t.Format("Mon 2 Jan")
}

func hoursText(t domain.ShiftTemplate) string {
	clock := func(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }
	return clock(t.StartMinute) + " to " + clock(t.EndMinute)
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
