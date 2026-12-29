package service

import (
	"context"
	"encoding/csv"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/jwt"
)

const (
	auditBuffer       = 4096
	auditWorkers      = 2
	auditWriteTimeout = 5 * time.Second
	// AuditExportLimit caps one CSV export.
	AuditExportLimit = 50_000
	// supportName stands in for a platform admin wherever a venue can see it.
	supportName = "Tavola support"
)

// AuditService records and reads the audit trail. Requests only place an entry
// on a queue; workers write it, so a slow database never slows a request.
type AuditService struct {
	repo repository.AuditStore
	jwt  *jwt.Manager

	mu     sync.RWMutex
	closed bool
	queue  chan domain.AuditLog
	wg     sync.WaitGroup
}

// NewAuditService constructs an AuditService and starts its writers.
func NewAuditService(repo repository.AuditStore, jwtMgr *jwt.Manager) *AuditService {
	s := &AuditService{repo: repo, jwt: jwtMgr, queue: make(chan domain.AuditLog, auditBuffer)}
	for range auditWorkers {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			for e := range s.queue {
				s.write(e)
			}
		}()
	}
	return s
}

// Enqueue hands an entry to the writers without ever blocking the caller. When
// the queue is full the entry goes to the application log instead.
func (s *AuditService) Enqueue(e domain.AuditLog) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.closed {
		select {
		case s.queue <- e:
			return
		default:
		}
	}
	logLostEntry(e, "audit: queue unavailable, entry not stored")
}

// Close stops accepting entries and waits for the queued ones to be written.
func (s *AuditService) Close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.queue)
	}
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *AuditService) write(e domain.AuditLog) {
	ctx, cancel := context.WithTimeout(context.Background(), auditWriteTimeout)
	defer cancel()
	s.identify(ctx, &e)
	if err := s.repo.Insert(ctx, &e); err != nil {
		log.Warn().Err(err).Msg("audit: write failed")
		logLostEntry(e, "audit: entry not stored")
	}
}

// identify links a sign-in attempt to the account it named: as the actor when it
// succeeded, as the target when it failed, since then nobody proved who they are.
func (s *AuditService) identify(ctx context.Context, e *domain.AuditLog) {
	if e.ActorType != domain.ActorAnonymous || e.ActorEmail == "" {
		return
	}
	if e.Action == domain.ActionPlatformSignIn {
		id, err := s.repo.FindAdmin(ctx, e.ActorEmail)
		if err != nil || id == nil {
			return
		}
		if e.Status < 400 {
			e.ActorType, e.ActorAdminID = domain.ActorPlatform, id
		} else {
			e.TargetType, e.TargetID = "platform admin", id.String()
		}
		return
	}
	id, err := s.repo.FindUser(ctx, e.VenueSlug, e.ActorEmail)
	if err != nil || id == nil {
		return
	}
	if e.Status < 400 && e.Action == domain.ActionSignIn {
		e.ActorType, e.ActorUserID = domain.ActorUser, id
	} else {
		e.TargetType, e.TargetID = "user", id.String()
	}
}

func logLostEntry(e domain.AuditLog, msg string) {
	log.Error().Str("action", e.Action).Str("path", e.Path).Int("status", e.Status).
		Str("actor_type", e.ActorType).Str("actor", e.ActorEmail).Str("target", e.TargetID).
		Str("request_id", e.RequestID).Msg(msg)
}

// VerifyMFA returns who an MFA challenge token was issued to.
func (s *AuditService) VerifyMFA(token string) (userID, venueID uuid.UUID, ok bool) {
	claims, err := s.jwt.Validate(token)
	if err != nil || claims.Type != jwt.MFAToken {
		return uuid.Nil, uuid.Nil, false
	}
	return claims.UserID, claims.VenueID, true
}

// List returns one page of entries and the total that match.
func (s *AuditService) List(ctx context.Context, f domain.AuditFilter) ([]domain.AuditLog, int, error) {
	entries, total, err := s.repo.List(ctx, f)
	if f.VenueScope != nil {
		for i := range entries {
			redactForVenue(&entries[i])
		}
	}
	return entries, total, err
}

// Stats summarises the matching entries.
func (s *AuditService) Stats(ctx context.Context, f domain.AuditFilter) (domain.AuditStats, error) {
	return s.repo.Stats(ctx, f)
}

// Actions lists the action names present, for the filter.
func (s *AuditService) Actions(ctx context.Context, venueID *uuid.UUID) ([]string, error) {
	return s.repo.Actions(ctx, venueID)
}

// NameLegacy names entries written before actions had readable names.
func (s *AuditService) NameLegacy(ctx context.Context) error {
	return s.repo.NameLegacy(ctx, domain.AuditAction)
}

// ExportCSV streams the matching entries, up to AuditExportLimit.
func (s *AuditService) ExportCSV(ctx context.Context, f domain.AuditFilter, out io.Writer) error {
	f.Limit, f.Offset = AuditExportLimit, 0
	w := csv.NewWriter(out)
	if err := w.Write([]string{"Time (UTC)", "Actor", "Actor type", "Venue", "Action", "Target", "Target ID",
		"Result", "Status", "IP address", "Device"}); err != nil {
		return err
	}
	err := s.repo.Each(ctx, f, func(e domain.AuditLog) error {
		if f.VenueScope != nil {
			redactForVenue(&e)
		}
		result := "Success"
		if e.Status >= 400 {
			result = "Failed"
		}
		row := []string{e.CreatedAt.UTC().Format(time.RFC3339), e.ActorEmail, e.ActorType, e.VenueName, e.Action,
			e.TargetType, e.TargetID, result, strconv.Itoa(e.Status), e.IP, e.UserAgent}
		for i := range row {
			row[i] = csvSafe(row[i])
		}
		return w.Write(row)
	})
	w.Flush()
	if err != nil {
		return err
	}
	return w.Error()
}

// redactForVenue hides which Tavola employee acted on a venue, and from where.
func redactForVenue(e *domain.AuditLog) {
	if e.ActorType != domain.ActorPlatform {
		return
	}
	e.ActorEmail, e.ActorAdminID, e.IP, e.UserAgent = supportName, nil, "", ""
}

// csvSafe stops a spreadsheet from running a cell as a formula. Emails, user
// agents and names all come from outside.
func csvSafe(s string) string {
	if t := strings.TrimLeft(s, " "); t != "" && strings.ContainsRune("=+-@\t\r\n", rune(t[0])) {
		return "'" + s
	}
	return s
}
