package handler

import (
	"bytes"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// AuditHandler serves the audit trail: all of it to platform admins, and to a
// venue only its own entries.
type AuditHandler struct{ audits *service.AuditService }

// NewAuditHandler constructs an AuditHandler.
func NewAuditHandler(audits *service.AuditService) *AuditHandler {
	return &AuditHandler{audits: audits}
}

// auditScope confines a request to one venue; nil means every venue.
type auditScope func(c *gin.Context) (*uuid.UUID, bool)

func platformScope(*gin.Context) (*uuid.UUID, bool) { return nil, true }

func venueScope(c *gin.Context) (*uuid.UUID, bool) {
	id, ok := venueID(c)
	if !ok || id == uuid.Nil {
		response.Unauthorized(c, "no venue context")
		return nil, false
	}
	return &id, true
}

func auditFilter(c *gin.Context, scope auditScope) (f domain.AuditFilter, ok bool) {
	if f.VenueScope, ok = scope(c); !ok {
		return f, false
	}
	q := &queryReader{c: c}
	f.Query = q.text("q")
	f.ActorTypes = q.list("actor_type")
	f.Actions = q.list("action")
	f.Outcomes = q.list("outcome")
	f.From, f.To = q.time("from"), q.time("to")
	f.TimeFrom, f.TimeTo = q.clock("time_from"), q.clock("time_to")
	f.Sort, f.Desc = c.Query("sort"), q.desc()
	f.TimeZone = "UTC"
	if tz := q.text("tz"); tz != "" {
		if _, err := time.LoadLocation(tz); err != nil || tz == "Local" {
			q.fail("tz")
		}
		f.TimeZone = tz
	}
	if people := q.ids("person"); len(people) > 0 {
		f.PersonID = &people[0]
	}
	if f.VenueScope == nil {
		f.VenueIDs = q.ids("venue")
	}
	return f, q.ok()
}

// List returns a page of entries.
// @Summary  List audit entries
// @Tags     audits
// @Produce  json
// @Security BearerAuth
// @Param    q query string false "search in actor, action and target"
// @Param    actor_type query []string false "user, platform, guest, anonymous"
// @Param    action query []string false "action names"
// @Param    outcome query []string false "success, failed"
// @Param    from query string false "RFC 3339 start"
// @Param    to query string false "RFC 3339 end"
// @Param    time_from query string false "HH:MM, daily"
// @Param    time_to query string false "HH:MM, daily"
// @Param    tz query string false "IANA zone of the daily hours"
// @Param    page query int false "page"
// @Param    per_page query int false "page size, up to 100"
// @Success  200 {object} response.Response
// @Router   /audits [get]
func (h *AuditHandler) List(scope auditScope) gin.HandlerFunc {
	return func(c *gin.Context) {
		f, ok := auditFilter(c, scope)
		if !ok {
			return
		}
		q := &queryReader{c: c}
		page, size := q.page()
		if !q.ok() {
			return
		}
		f.Limit, f.Offset = size, (page-1)*size
		entries, total, err := h.audits.List(c.Request.Context(), f)
		if err != nil {
			respondPlatformError(c, err)
			return
		}
		paginate(c, entries, page, size, total)
	}
}

// Stats summarises the entries matching the filters.
// @Summary  Audit figures
// @Tags     audits
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /audits/stats [get]
func (h *AuditHandler) Stats(scope auditScope) gin.HandlerFunc {
	return func(c *gin.Context) {
		f, ok := auditFilter(c, scope)
		if !ok {
			return
		}
		stats, err := h.audits.Stats(c.Request.Context(), f)
		if err != nil {
			respondPlatformError(c, err)
			return
		}
		response.OK(c, stats)
	}
}

// Actions lists the action names that occur, for the filter.
// @Summary  Audit action names
// @Tags     audits
// @Produce  json
// @Security BearerAuth
// @Success  200 {object} response.Response
// @Router   /audits/actions [get]
func (h *AuditHandler) Actions(scope auditScope) gin.HandlerFunc {
	return func(c *gin.Context) {
		venue, ok := scope(c)
		if !ok {
			return
		}
		actions, err := h.audits.Actions(c.Request.Context(), venue)
		if err != nil {
			respondPlatformError(c, err)
			return
		}
		response.OK(c, actions)
	}
}

// Export streams the entries matching the filters as CSV.
// @Summary  Export audit entries
// @Tags     audits
// @Produce  text/csv
// @Security BearerAuth
// @Success  200 {file} file
// @Router   /audits/export.csv [get]
func (h *AuditHandler) Export(scope auditScope) gin.HandlerFunc {
	return func(c *gin.Context) {
		f, ok := auditFilter(c, scope)
		if !ok {
			return
		}
		// Built in memory (the row limit bounds it) so a failure is still a proper
		// error and never a file that silently stops halfway.
		var out bytes.Buffer
		if err := h.audits.ExportCSV(c.Request.Context(), f, &out); err != nil {
			respondPlatformError(c, err)
			return
		}
		c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="audits-%s.csv"`,
			time.Now().UTC().Format("2006-01-02")))
		c.Header("Cache-Control", "no-store")
		c.Data(http.StatusOK, "text/csv; charset=utf-8", out.Bytes())
	}
}
