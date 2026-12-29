package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/push"
	"github.com/Elissa-DI/tavola/internal/repository"
)

const (
	pushQueue       = 2048
	pushWorkers     = 2
	pushAtOnce      = 100              // jobs answered with one request, when that many wait
	pushLookupTime  = 5 * time.Second  // finding the phones of one job
	pushDrainTime   = 8 * time.Second  // finishing the queue on shutdown
	receiptAge      = 15 * time.Minute // Expo's advice: receipts need some time
	receiptInterval = time.Minute
	maxReceiptsKept = 20_000
)

// PushSender hands messages to a push provider. *push.Client implements it.
type PushSender interface {
	Send(ctx context.Context, msgs []domain.PushMessage) []push.Result
	Receipts(ctx context.Context, ids []string) (map[string]push.Result, error)
}

// PushService knows which phones to reach and sends to them. Callers only put a
// job on a queue, so a slow push service or database never holds up an order.
type PushService struct {
	devices repository.PushDeviceRepository
	sender  PushSender

	mu     sync.RWMutex
	closed bool
	queue  chan pushJob
	wg     sync.WaitGroup
	ctx    context.Context
	cancel context.CancelFunc

	receiptMu sync.Mutex
	receipts  []sentPush
}

// pushJob is one piece of news: for a staff member or for a guest.
type pushJob struct {
	staff *domain.InAppNotification
	guest *GuestNews
}

type sentPush struct {
	receipt string
	token   string
	at      time.Time
}

// NewPushService constructs a PushService. With a nil sender phones can register
// but nothing is sent.
func NewPushService(devices repository.PushDeviceRepository, sender PushSender) *PushService {
	s := &PushService{devices: devices, sender: sender, queue: make(chan pushJob, pushQueue)}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	if sender == nil {
		s.closed = true
		return s
	}
	for range pushWorkers {
		s.wg.Add(1)
		go s.work()
	}
	go s.checkReceipts()
	return s
}

// --- devices ---

func checkDevice(d domain.PushDevice) error {
	if !domain.ValidPushToken(d.Token) {
		return fmt.Errorf("%w: this is not a push token", domain.ErrInvalidInput)
	}
	if d.Platform != "ios" && d.Platform != "android" {
		return fmt.Errorf("%w: platform must be ios or android", domain.ErrInvalidInput)
	}
	return nil
}

// RegisterStaff sends the notifications of a signed-in person to this phone, for
// as long as the session lasts.
func (s *PushService) RegisterStaff(ctx context.Context, d domain.StaffPushDevice) error {
	if err := checkDevice(d.PushDevice); err != nil {
		return err
	}
	return s.devices.SaveStaff(ctx, d)
}

// RemoveStaff stops notifications on one of the person's own phones.
func (s *PushService) RemoveStaff(ctx context.Context, userID uuid.UUID, token string) error {
	return s.devices.DeleteStaff(ctx, userID, token)
}

// RegisterGuest sends the news of one order to a guest's phone.
func (s *PushService) RegisterGuest(ctx context.Context, slug, orderToken string, d domain.PushDevice) error {
	if err := checkDevice(d); err != nil {
		return err
	}
	err := s.devices.SaveGuest(ctx, slug, orderToken, d)
	if errors.Is(err, domain.ErrConflict) {
		return fmt.Errorf("%w: other phones already get the news of this order", domain.ErrInvalidInput)
	}
	return err
}

// --- queue ---

// Push sends an in-app notification to its owner's phones as well.
func (s *PushService) Push(item domain.InAppNotification) {
	if _, ok := domain.PushChannel(item.Kind); ok {
		s.enqueue(pushJob{staff: &item})
	}
}

// OrderNews tells a guest what happened to their order.
func (s *PushService) OrderNews(news GuestNews) { s.enqueue(pushJob{guest: &news}) }

func (s *PushService) enqueue(job pushJob) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return
	}
	select {
	case s.queue <- job:
	default:
		log.Error().Msg("push: queue is full, a notification was dropped")
	}
}

// Close stops accepting news and gives what is queued a moment to go out.
func (s *PushService) Close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.queue)
	}
	s.mu.Unlock()
	late := time.AfterFunc(pushDrainTime, s.cancel)
	defer late.Stop()
	s.wg.Wait()
	s.cancel()
}

func (s *PushService) work() {
	defer s.wg.Done()
	for job := range s.queue {
		jobs := []pushJob{job}
		for len(jobs) < pushAtOnce {
			next, waiting := s.next()
			if !waiting {
				break
			}
			jobs = append(jobs, next)
		}
		s.deliver(jobs)
	}
}

// next takes a job that is already waiting. It never blocks.
func (s *PushService) next() (pushJob, bool) {
	select {
	case job, open := <-s.queue:
		return job, open
	default:
		return pushJob{}, false
	}
}

func (s *PushService) deliver(jobs []pushJob) {
	defer func() {
		if p := recover(); p != nil {
			log.Error().Interface("panic", p).Msg("push: delivery crashed")
		}
	}()
	var msgs []domain.PushMessage
	for _, job := range jobs {
		found, err := s.messages(job)
		if err != nil {
			log.Warn().Err(err).Msg("push: could not find the phones to send to")
			continue
		}
		msgs = append(msgs, found...)
	}
	if len(msgs) == 0 {
		return
	}
	at := time.Now()
	results := s.sender.Send(s.ctx, msgs)
	dead, failed := []string{}, map[string]int{}
	s.receiptMu.Lock()
	for i, r := range results {
		switch {
		case r.Dead():
			dead = append(dead, msgs[i].Token)
		case r.Error != "":
			failed[r.Error]++
		case r.Receipt != "":
			s.receipts = append(s.receipts, sentPush{receipt: r.Receipt, token: msgs[i].Token, at: at})
		}
	}
	if extra := len(s.receipts) - maxReceiptsKept; extra > 0 {
		s.receipts = s.receipts[extra:]
	}
	s.receiptMu.Unlock()
	s.report("push: not accepted", failed)
	s.forget(dead, at)
}

// messages finds the phones for one job. Sessions are checked here, just before
// sending, so somebody who signed out a second ago gets nothing.
func (s *PushService) messages(job pushJob) ([]domain.PushMessage, error) {
	ctx, cancel := context.WithTimeout(s.ctx, pushLookupTime)
	defer cancel()
	if job.guest != nil {
		return s.guestMessages(ctx, *job.guest)
	}
	n := job.staff
	channel, _ := domain.PushChannel(n.Kind)
	tokens, err := s.devices.StaffTokens(ctx, n.VenueID, n.UserID)
	if err != nil {
		return nil, err
	}
	data := map[string]string{"kind": n.Kind, "notification_id": n.ID.String()}
	if n.WebLink != nil {
		data["web_link"] = *n.WebLink
	}
	for _, key := range []string{"order_id", "call_id"} {
		if id, ok := n.Metadata[key].(string); ok {
			data[key] = id
		}
	}
	return pushTo(tokens, n.Title, n.Body, channel, data), nil
}

func pushTo(tokens []string, title, body, channel string, data map[string]string) []domain.PushMessage {
	out := make([]domain.PushMessage, 0, len(tokens))
	for _, token := range tokens {
		out = append(out, domain.PushMessage{Token: token, Title: title, Body: body, Channel: channel, Data: data})
	}
	return out
}

// --- receipts ---

// checkReceipts learns which phones are gone. Receipts are kept in memory only:
// losing them in a restart costs nothing, the next push to a dead phone tells.
func (s *PushService) checkReceipts() {
	tick := time.NewTicker(receiptInterval)
	defer tick.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-tick.C:
			s.readReceipts(time.Now().Add(-receiptAge))
		}
	}
}

func (s *PushService) readReceipts(sentBefore time.Time) {
	s.receiptMu.Lock()
	var due, later []sentPush
	for _, r := range s.receipts {
		if r.at.Before(sentBefore) {
			due = append(due, r)
		} else {
			later = append(later, r)
		}
	}
	s.receipts = later
	s.receiptMu.Unlock()
	if len(due) == 0 {
		return
	}
	ids := make([]string, 0, len(due))
	for _, r := range due {
		ids = append(ids, r.receipt)
	}
	got, err := s.sender.Receipts(s.ctx, ids)
	if err != nil {
		log.Warn().Err(err).Msg("push: receipts could not be read")
	}
	failed := map[string]int{}
	for _, r := range due {
		switch result := got[r.receipt]; {
		case result.Dead():
			s.forget([]string{r.token}, r.at)
		case result.Error != "":
			failed[result.Error]++
		}
	}
	s.report("push: not delivered", failed)
}

func (s *PushService) forget(tokens []string, seenBefore time.Time) {
	if len(tokens) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, pushLookupTime)
	defer cancel()
	if err := s.devices.DeleteDead(ctx, tokens, seenBefore); err != nil {
		log.Warn().Err(err).Msg("push: phones that are gone could not be removed")
	}
}

// report logs failures by reason. Tokens stay out of the log: whoever has one can
// send to that phone.
func (s *PushService) report(msg string, failed map[string]int) {
	for reason, count := range failed {
		log.Warn().Str("reason", reason).Int("count", count).Msg(msg)
	}
}
