// Package scheduler runs lightweight recurring jobs inside the API process. It
// is intentionally simple: a ticker per job that stops when the context is
// cancelled (graceful shutdown). For multi-replica deployments these jobs should
// move to a single leader or an external cron so they do not run N times; that
// migration is tracked in the roadmap.
package scheduler

import (
	"context"
	"time"

	"github.com/rs/zerolog/log"
)

// Job is a unit of recurring work.
type Job struct {
	Name     string
	Interval time.Duration
	Run      func(ctx context.Context) error
}

// Start launches each job in its own goroutine. It runs once shortly after
// start, then every Interval, until ctx is cancelled.
func Start(ctx context.Context, jobs ...Job) {
	for _, j := range jobs {
		go run(ctx, j)
	}
}

func run(ctx context.Context, j Job) {
	if j.Interval <= 0 {
		j.Interval = time.Hour
	}
	// Small initial delay so startup is not blocked by job work.
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if err := j.Run(ctx); err != nil {
				log.Warn().Err(err).Str("job", j.Name).Msg("scheduled job failed")
			}
			timer.Reset(j.Interval)
		}
	}
}
