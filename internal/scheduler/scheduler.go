package scheduler

import (
	"log"
	"time"
)

type Scheduler struct {
	times    []string // "HH:MM" format
	loc      *time.Location
	onReport func()
	stopCh   chan struct{}
}

func New(times []string, timezone string, onReport func()) (*Scheduler, error) {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, err
	}
	return &Scheduler{
		times:    times,
		loc:      loc,
		onReport: onReport,
		stopCh:   make(chan struct{}),
	}, nil
}

func (s *Scheduler) Start() {
	go s.run()
}

func (s *Scheduler) Stop() {
	close(s.stopCh)
}

func (s *Scheduler) run() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	lastTriggered := ""

	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			now := time.Now().In(s.loc)
			current := now.Format("15:04")

			for _, t := range s.times {
				if current == t && lastTriggered != current {
					lastTriggered = current
					log.Printf("[scheduler] triggering report at %s", current)
					go s.onReport()
				}
			}

			// Reset lastTriggered when minute changes
			if current != lastTriggered {
				// Only reset if we've moved past the trigger minute
				triggered := false
				for _, t := range s.times {
					if current == t {
						triggered = true
					}
				}
				if !triggered {
					lastTriggered = ""
				}
			}
		}
	}
}
