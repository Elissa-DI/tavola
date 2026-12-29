package middleware

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
)

type auditSpy struct {
	entries []domain.AuditLog
	user    uuid.UUID
}

func (s *auditSpy) Enqueue(e domain.AuditLog) { s.entries = append(s.entries, e) }
func (s *auditSpy) VerifyMFA(tok string) (uuid.UUID, uuid.UUID, bool) {
	return s.user, uuid.New(), tok == "good"
}

func auditRouter(spy *auditSpy, status int, seen *string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Recovery(), AuditLogger(spy))
	h := func(c *gin.Context) {
		b, _ := io.ReadAll(c.Request.Body)
		*seen = string(b)
		c.Status(status)
	}
	for _, p := range []string{"/auth/login", "/auth/mfa/verify", "/auth/refresh", "/orders/:id/cancel",
		"/public/venues/:slug/tables/:code/call-waiter", "/platform/venue-types/:key"} {
		r.POST("/api/v1"+p, h)
		r.GET("/api/v1"+p, h)
	}
	r.POST("/api/v1/boom", func(*gin.Context) { panic("boom") })
	return r
}

func send(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	req.Header.Set("User-Agent", "Test/1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestAuditNeverRecordsSecretsAndKeepsTheBody(t *testing.T) {
	spy, seen := &auditSpy{}, ""
	body := `{"venue_slug":"The-Bar","email":"a@b.co","password":"hunter2-secret","filler":"` + strings.Repeat("x", maxSignInBody) + `"}`
	send(auditRouter(spy, 401, &seen), "POST", "/auth/login", body)
	if seen != body {
		t.Fatal("the handler did not get the whole body")
	}
	// Small enough to be read this time.
	body = `{"venue_slug":"The-Bar","email":"a@b.co","password":"hunter2-secret"}`
	send(auditRouter(spy, 401, &seen), "POST", "/auth/login", body)
	if seen != body || len(spy.entries) != 2 {
		t.Fatalf("body %q, %d entries", seen, len(spy.entries))
	}
	e := spy.entries[1]
	if e.ActorEmail != "a@b.co" || e.VenueSlug != "the-bar" || e.Status != 401 || e.Action != domain.ActionSignIn {
		t.Errorf("wrong entry: %+v", e)
	}
	raw, _ := json.Marshal(spy.entries)
	if strings.Contains(string(raw), "hunter2") {
		t.Error("the password was recorded")
	}

	// A password typed into the email field is not an address, so it is dropped.
	send(auditRouter(spy, 401, &seen), "POST", "/auth/login", `{"venue_slug":"b","email":"hunter2-secret","password":""}`)
	if got := spy.entries[2].ActorEmail; got != "" {
		t.Errorf("recorded %q as an email", got)
	}
}

func TestAuditSkipsReadsAndRefreshes(t *testing.T) {
	spy, seen := &auditSpy{}, ""
	r := auditRouter(spy, 200, &seen)
	send(r, "GET", "/orders/x/cancel", "")
	send(r, "POST", "/auth/refresh", "{}")
	send(r, "POST", "/no/such/route", "{}")
	if len(spy.entries) != 0 {
		t.Errorf("recorded %+v", spy.entries)
	}
}

func TestAuditTargets(t *testing.T) {
	spy, seen := &auditSpy{user: uuid.New()}, ""
	r := auditRouter(spy, 200, &seen)
	id := uuid.New()
	send(r, "POST", "/orders/"+id.String()+"/cancel", "")
	send(r, "POST", "/public/venues/the-bar/tables/SECRETCODE/call-waiter", "")
	send(r, "POST", "/platform/venue-types/hotel", "")
	send(r, "POST", "/auth/mfa/verify", `{"mfa_token":"good","code":"123456"}`)
	order, guest, vt, mfa := spy.entries[0], spy.entries[1], spy.entries[2], spy.entries[3]
	if order.TargetID != id.String() {
		t.Errorf("order target %q", order.TargetID)
	}
	if guest.TargetID != "" || guest.ActorType != domain.ActorGuest || guest.VenueSlug != "the-bar" ||
		strings.Contains(guest.Path, "SECRETCODE") {
		t.Errorf("guest entry leaks the table code: %+v", guest)
	}
	if vt.TargetID != "hotel" {
		t.Errorf("venue type target %q", vt.TargetID)
	}
	if mfa.ActorUserID == nil || *mfa.ActorUserID != spy.user {
		t.Errorf("mfa sign-in not attributed: %+v", mfa)
	}
}

func TestAuditRecordsPanics(t *testing.T) {
	spy, seen := &auditSpy{}, ""
	w := send(auditRouter(spy, 200, &seen), "POST", "/boom", "")
	if w.Code != 500 || len(spy.entries) != 1 || spy.entries[0].Status != 500 {
		t.Errorf("code %d, entries %+v", w.Code, spy.entries)
	}
}
