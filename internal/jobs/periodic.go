package jobs

import (
	"fmt"
	"time"

	"github.com/riverqueue/river"

	storequeue "gothreads/internal/store/queue"
)

const day = 24 * time.Hour

// Period is the uniqueness window for each periodic insert, so a restart or
// leader change inside the window can't enqueue the same job twice.
type Schedule struct {
	Timing river.PeriodicSchedule
	Period time.Duration
}

type Periodic struct {
	Name        string
	Schedule    Schedule
	Processor   JobProcessor
	MaxAttempts int
	Priority    int
}

type dailySchedule struct {
	hour   int
	minute int
}

func Daily(hour, minute int) Schedule {
	return Schedule{Timing: dailySchedule{hour: hour, minute: minute}, Period: day}
}

func Every(interval time.Duration) Schedule {
	return Schedule{Timing: river.PeriodicInterval(interval), Period: interval}
}

func (s dailySchedule) Next(t time.Time) time.Time {
	t = t.UTC()
	next := time.Date(t.Year(), t.Month(), t.Day(), s.hour, s.minute, 0, 0, time.UTC)
	if !next.After(t) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

type periodicSpec struct {
	ID       string
	Schedule river.PeriodicSchedule
	Args     *storequeue.JobArgs
	Opts     *river.InsertOpts
}

func periodicJobs(entries []Periodic) ([]periodicSpec, error) {
	seen := make(map[string]bool, len(entries))
	specs := make([]periodicSpec, 0, len(entries))
	for _, entry := range entries {
		switch {
		case entry.Name == "":
			return nil, fmt.Errorf("failed to register periodic job: name is required")
		case seen[entry.Name]:
			return nil, fmt.Errorf("failed to register periodic job %q: duplicate name", entry.Name)
		case entry.Schedule.Timing == nil:
			return nil, fmt.Errorf("failed to register periodic job %q: schedule is required", entry.Name)
		case entry.Processor == nil:
			return nil, fmt.Errorf("failed to register periodic job %q: processor is required", entry.Name)
		}
		seen[entry.Name] = true

		args, opts, err := storequeue.InsertParams(storequeue.EnqueueInput{
			Kind:     entry.Name,
			DedupKey: entry.Name,
			Options:  storequeue.EnqueueOptions{UniquePeriod: entry.Schedule.Period, MaxAttempts: entry.MaxAttempts, Priority: entry.Priority},
		})
		if err != nil {
			return nil, fmt.Errorf("failed to build periodic job %q: %w", entry.Name, err)
		}
		specs = append(specs, periodicSpec{ID: entry.Name, Schedule: entry.Schedule.Timing, Args: args, Opts: opts})
	}
	return specs, nil
}

func (s periodicSpec) riverJob() *river.PeriodicJob {
	return river.NewPeriodicJob(s.Schedule, func() (river.JobArgs, *river.InsertOpts) {
		args, opts := *s.Args, *s.Opts
		return &args, &opts
	}, &river.PeriodicJobOpts{ID: s.ID, RunOnStart: false})
}
