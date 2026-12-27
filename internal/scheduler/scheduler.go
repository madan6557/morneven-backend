package scheduler

import (
	"context"
	"time"

	"github.com/robfig/cron/v3"
)

// NextRunAt computes the next execution time for a one-time or recurring cron schedule.
// Past one-time schedules return nil, and missed weekly/cron runs advance directly to the next future occurrence.
func NextRunAt(scheduleType string, cronExpr string, oneTimeAt *time.Time, now time.Time) *time.Time {
	if scheduleType == "once" {
		if oneTimeAt == nil || !oneTimeAt.After(now) {
			return nil
		}
		t := oneTimeAt.UTC()
		return &t
	}
	if cronExpr == "" {
		return nil
	}
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	sched, err := parser.Parse(cronExpr)
	if err != nil {
		return nil
	}
	next := sched.Next(now.UTC())
	return &next
}

type Worker struct {
	stopCh chan struct{}
}

func Start(fn func(ctx context.Context), interval time.Duration) *Worker {
	w := &Worker{stopCh: make(chan struct{})}
	if interval <= 0 {
		interval = time.Minute
	}
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-w.stopCh:
				return
			case <-t.C:
				if fn != nil {
					fn(context.Background())
				}
			}
		}
	}()
	return w
}

func (w *Worker) Stop() {
	if w == nil {
		return
	}
	select {
	case <-w.stopCh:
	default:
		close(w.stopCh)
	}
}
