package handler

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // zone names must resolve on servers without zone files

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// respondPlatformError adds refusals written for people to the usual mapping.
func respondPlatformError(c *gin.Context, err error) {
	var rule *domain.RuleError
	if errors.As(err, &rule) {
		response.Conflict(c, rule.Msg)
		return
	}
	respondAccountError(c, err)
}

// queryReader reads listing filters from the query string and keeps the first
// mistake.
type queryReader struct {
	c   *gin.Context
	err error
}

func (q *queryReader) fail(name string) {
	if q.err == nil {
		q.err = fmt.Errorf("%s is not valid", name)
	}
}

// ok answers 400 when any value was malformed.
func (q *queryReader) ok() bool {
	if q.err != nil {
		response.BadRequest(q.c, q.err.Error(), nil)
		return false
	}
	return true
}

func (q *queryReader) text(name string) string {
	v := strings.TrimSpace(q.c.Query(name))
	if len(v) > 200 || strings.ContainsRune(v, 0) {
		q.fail(name)
		return ""
	}
	return v
}

// list reads a repeated parameter: ?status=active&status=locked.
func (q *queryReader) list(name string) []string {
	var out []string
	for _, v := range q.c.QueryArray(name) {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	if len(out) > 100 {
		q.fail(name)
		return nil
	}
	return out
}

func (q *queryReader) ids(name string) []uuid.UUID {
	var out []uuid.UUID
	for _, v := range q.list(name) {
		id, err := uuid.Parse(v)
		if err != nil {
			q.fail(name)
			return nil
		}
		out = append(out, id)
	}
	return out
}

func (q *queryReader) time(name string) *time.Time {
	v := q.c.Query(name)
	if v == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		q.fail(name)
		return nil
	}
	return &t
}

func (q *queryReader) clock(name string) string {
	v := q.c.Query(name)
	if v == "" {
		return ""
	}
	if _, err := time.Parse("15:04", v); err != nil {
		q.fail(name)
		return ""
	}
	return v
}

func (q *queryReader) number(name string, def, lo, hi int) int {
	v := q.c.Query(name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi {
		q.fail(name)
		return def
	}
	return n
}

// page returns the page number and size.
func (q *queryReader) page() (page, size int) {
	return q.number("page", 1, 1, 1_000_000), q.number("per_page", 20, 1, 100)
}

func (q *queryReader) desc() bool { return q.c.Query("dir") == "desc" }

func paginate(c *gin.Context, data any, page, size, total int) {
	response.Paginated(c, data, response.Pagination{
		Page: page, PerPage: size, Total: total,
	})
}
