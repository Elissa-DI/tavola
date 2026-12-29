package handler

import (
	"errors"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// ShiftHandler exposes the venue's roster, who worked, and each person's own
// shifts.
type ShiftHandler struct {
	shifts *service.ShiftService
}

// NewShiftHandler constructs a ShiftHandler.
func NewShiftHandler(shifts *service.ShiftService) *ShiftHandler {
	return &ShiftHandler{shifts: shifts}
}

// respondStaffError answers refusals with the reason written for people.
func respondStaffError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, domain.ErrModuleDisabled):
		response.Forbidden(c, "shift management is turned off for this venue")
	case errors.Is(err, domain.ErrForbidden):
		response.Forbidden(c, detail(err, domain.ErrForbidden))
	default:
		respondWithDetail(c, err)
	}
}

// queryDay reads an optional date from the query string, answering 422 when it
// is not one.
func queryDay(c *gin.Context, name string) (domain.Day, bool) {
	raw := c.Query(name)
	if raw == "" {
		return "", true
	}
	d, err := domain.ParseDay(raw)
	if err != nil {
		respondStaffError(c, err)
		return "", false
	}
	return d, true
}

// day converts a date the validator has already checked.
func day(s string) domain.Day { return domain.Day(s) }

// Roster returns one week of the roster.
// @Summary  Weekly shift roster
// @Tags     shifts
// @Produce  json
// @Security BearerAuth
// @Param    week query string false "any date in the week, YYYY-MM-DD"
// @Success  200 {object} response.Response
// @Router   /shifts/roster [get]
func (h *ShiftHandler) Roster(c *gin.Context) {
	week, ok := queryDay(c, "week")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	v, err := h.shifts.Roster(c.Request.Context(), vid, week)
	if err != nil {
		respondStaffError(c, err)
		return
	}
	response.OK(c, v)
}

// Mine returns the signed-in person's shifts.
// @Summary  My shifts
// @Tags     shifts
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /me/shifts [get]
func (h *ShiftHandler) Mine(c *gin.Context) {
	uid, _ := actorUserID(c)
	h.person(c, uid)
}

// Person returns one staff member's shifts.
// @Summary  A staff member's shifts
// @Tags     shifts
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "user id"
// @Success  200 {object} response.Response
// @Router   /shifts/people/{id} [get]
func (h *ShiftHandler) Person(c *gin.Context) {
	if id, ok := pathID(c, "id"); ok {
		h.person(c, id)
	}
}

func (h *ShiftHandler) person(c *gin.Context, user uuid.UUID) {
	vid, _ := venueID(c)
	v, err := h.shifts.ForPerson(c.Request.Context(), vid, user)
	if err != nil {
		respondStaffError(c, err)
		return
	}
	response.OK(c, v)
}

// Attendance lists who worked between two dates.
// @Summary  Shift attendance
// @Tags     shifts
// @Produce  json
// @Security BearerAuth
// @Param    from query string false "first date, default 30 days ago"
// @Param    to query string false "last date, default today"
// @Success  200 {object} response.Response
// @Router   /shifts/attendance [get]
func (h *ShiftHandler) Attendance(c *gin.Context) {
	from, ok := queryDay(c, "from")
	if !ok {
		return
	}
	to, ok := queryDay(c, "to")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	list, err := h.shifts.Attendance(c.Request.Context(), vid, from, to)
	if err != nil {
		respondStaffError(c, err)
		return
	}
	response.OK(c, gin.H{"attendance": list})
}

type shiftSettingsRequest struct {
	Timezone string `json:"timezone" validate:"required,max=64"`
}

// SaveSettings changes the venue's timezone.
// @Summary  Save shift settings
// @Tags     shifts
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body shiftSettingsRequest true "settings"
// @Success  200 {object} response.Response
// @Router   /shifts/settings [put]
func (h *ShiftHandler) SaveSettings(c *gin.Context) {
	var req shiftSettingsRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	if err := h.shifts.SetTimezone(c.Request.Context(), vid, uid, req.Timezone); err != nil {
		respondStaffError(c, err)
		return
	}
	response.OK(c, gin.H{"timezone": req.Timezone})
}

type shiftTemplateRequest struct {
	Name         string `json:"name" validate:"required,min=2,max=60"`
	StartMinute  *int   `json:"start_minute" validate:"required,min=0,max=1439"`
	EndMinute    *int   `json:"end_minute" validate:"required,min=0,max=1439"`
	Color        string `json:"color" validate:"required,max=20"`
	Days         []int  `json:"days" validate:"required,min=1,max=7,dive,min=1,max=7"`
	BreakMinutes int    `json:"break_minutes" validate:"min=0,max=720"`
	MinStaff     int    `json:"min_staff" validate:"min=0,max=100"`
	TakesOrders  bool   `json:"takes_orders"`
}

func (r shiftTemplateRequest) input() service.TemplateInput {
	return service.TemplateInput{
		Name: r.Name, StartMinute: *r.StartMinute, EndMinute: *r.EndMinute, Color: r.Color, Days: r.Days,
		BreakMinutes: r.BreakMinutes, MinStaff: r.MinStaff, TakesOrders: r.TakesOrders,
	}
}

// CreateTemplate adds a shift.
// @Summary  Create a shift
// @Tags     shifts
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body shiftTemplateRequest true "shift"
// @Success  201 {object} response.Response
// @Router   /shifts/templates [post]
func (h *ShiftHandler) CreateTemplate(c *gin.Context) {
	var req shiftTemplateRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	t, err := h.shifts.CreateTemplate(c.Request.Context(), vid, uid, req.input())
	if err != nil {
		respondStaffError(c, err)
		return
	}
	response.Created(c, t)
}

// UpdateTemplate edits a shift for everybody on it.
// @Summary  Update a shift
// @Tags     shifts
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "shift id"
// @Param    body body shiftTemplateRequest true "shift"
// @Success  200 {object} response.Response
// @Router   /shifts/templates/{id} [put]
func (h *ShiftHandler) UpdateTemplate(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req shiftTemplateRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	t, err := h.shifts.UpdateTemplate(c.Request.Context(), vid, uid, id, req.input())
	if err != nil {
		respondStaffError(c, err)
		return
	}
	response.OK(c, t)
}

// DeleteTemplate removes a shift and takes everybody off it from now on.
// @Summary  Delete a shift
// @Tags     shifts
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "shift id"
// @Success  200 {object} response.Response
// @Router   /shifts/templates/{id} [delete]
func (h *ShiftHandler) DeleteTemplate(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	if err := h.shifts.DeleteTemplate(c.Request.Context(), vid, uid, id); err != nil {
		respondStaffError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "shift deleted"})
}

// Either dates, or days with start_date and an optional end_date.
type assignShiftRequest struct {
	UserIDs    []uuid.UUID `json:"user_ids" validate:"required,min=1,max=50"`
	TemplateID uuid.UUID   `json:"template_id" validate:"required"`
	Dates      []string    `json:"dates" validate:"omitempty,max=62,dive,datetime=2006-01-02"`
	Days       []int       `json:"days" validate:"required_without=Dates,omitempty,max=7,dive,min=1,max=7"`
	StartDate  string      `json:"start_date" validate:"required_without=Dates,omitempty,datetime=2006-01-02"`
	EndDate    *string     `json:"end_date" validate:"omitempty,datetime=2006-01-02"`
}

// Assign puts people on a shift.
// @Summary  Assign staff to a shift
// @Tags     shifts
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body assignShiftRequest true "assignment"
// @Success  201 {object} response.Response
// @Router   /shifts/assignments [post]
func (h *ShiftHandler) Assign(c *gin.Context) {
	var req assignShiftRequest
	if !bindJSON(c, &req) {
		return
	}
	in := service.AssignShiftInput{UserIDs: req.UserIDs, TemplateID: req.TemplateID, Days: req.Days, StartDate: day(req.StartDate)}
	if req.EndDate != nil {
		end := day(*req.EndDate)
		in.EndDate = &end
	}
	for _, d := range req.Dates {
		in.Dates = append(in.Dates, day(d))
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	n, err := h.shifts.Assign(c.Request.Context(), vid, uid, in)
	if err != nil {
		respondStaffError(c, err)
		return
	}
	response.Created(c, gin.H{"people": n})
}

// Unassign takes a person off an assignment from a date on.
// @Summary  Remove a shift assignment
// @Tags     shifts
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "assignment id"
// @Param    from query string true "first day no longer worked"
// @Success  200 {object} response.Response
// @Router   /shifts/assignments/{id} [delete]
func (h *ShiftHandler) Unassign(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	from, ok := queryDay(c, "from")
	if !ok {
		return
	}
	if from == "" {
		response.UnprocessableEntity(c, "say from which day", nil)
		return
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	if err := h.shifts.Unassign(c.Request.Context(), vid, uid, id, from); err != nil {
		respondStaffError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "removed from the shift"})
}

type shiftDayRequest struct {
	AssignmentID uuid.UUID `json:"assignment_id" validate:"required"`
	Date         string    `json:"date" validate:"required,datetime=2006-01-02"`
}

func (r shiftDayRequest) ref() service.ShiftDayRef {
	return service.ShiftDayRef{AssignmentID: r.AssignmentID, Date: day(r.Date)}
}

type shiftExceptionRequest struct {
	shiftDayRequest
	Kind     string           `json:"kind" validate:"required,oneof=off swap"`
	UserID   uuid.UUID        `json:"user_id" validate:"required_if=Kind swap"`
	Note     string           `json:"note" validate:"max=200"`
	InReturn *shiftDayRequest `json:"in_return" validate:"omitempty"`
}

// SetException gives a day off or hands one shift to somebody else.
// @Summary  Change one day of a shift
// @Tags     shifts
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body shiftExceptionRequest true "change"
// @Success  200 {object} response.Response
// @Router   /shifts/exceptions [put]
func (h *ShiftHandler) SetException(c *gin.Context) {
	var req shiftExceptionRequest
	if !bindJSON(c, &req) {
		return
	}
	in := service.ExceptionInput{
		AssignmentID: req.AssignmentID, Date: day(req.Date), Kind: domain.ShiftExceptionKind(req.Kind),
		UserID: req.UserID, Note: req.Note,
	}
	if req.InReturn != nil {
		ref := req.InReturn.ref()
		in.InReturn = &ref
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	if err := h.shifts.SetException(c.Request.Context(), vid, uid, in); err != nil {
		respondStaffError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "roster updated"})
}

// ClearException puts a changed day back to normal.
// @Summary  Undo a day's change
// @Tags     shifts
// @Produce  json
// @Security BearerAuth
// @Param    id path string true "assignment id"
// @Param    date query string true "the changed day"
// @Success  200 {object} response.Response
// @Router   /shifts/assignments/{id}/exception [delete]
func (h *ShiftHandler) ClearException(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	date, ok := queryDay(c, "date")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	if err := h.shifts.ClearException(c.Request.Context(), vid, uid, service.ShiftDayRef{AssignmentID: id, Date: date}); err != nil {
		respondStaffError(c, err)
		return
	}
	response.OK(c, gin.H{"message": "roster updated"})
}

type copyWeekRequest struct {
	FromWeek string `json:"from_week" validate:"required,datetime=2006-01-02"`
	ToWeek   string `json:"to_week" validate:"required,datetime=2006-01-02"`
}

// CopyWeek repeats one week's single-day shifts in another.
// @Summary  Copy a week of the roster
// @Tags     shifts
// @Accept   json
// @Produce  json
// @Security BearerAuth
// @Param    body body copyWeekRequest true "weeks"
// @Success  200 {object} response.Response
// @Router   /shifts/copy-week [post]
func (h *ShiftHandler) CopyWeek(c *gin.Context) {
	var req copyWeekRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	res, err := h.shifts.CopyWeek(c.Request.Context(), vid, uid, day(req.FromWeek), day(req.ToWeek))
	if err != nil {
		respondStaffError(c, err)
		return
	}
	response.OK(c, res)
}
