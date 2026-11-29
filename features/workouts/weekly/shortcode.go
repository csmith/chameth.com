package weekly

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"chameth.com/chameth.com/features/shortcodes"
	"chameth.com/chameth.com/features/workouts"
	"tailscale.com/tsnet"
)

const (
	shortcodeVersion = 1
	refreshFrequency = 6 * time.Hour
)

func RegisterShortcodes(mgr *shortcodes.Manager, ts *tsnet.Server) {
	mgr.RegisterData(
		"runningweeks",
		shortcodeVersion,
		func(ctx context.Context, args []string) (shortcodes.Result[[]week], error) {
			return retrieve(ctx, ts.HTTPClient(), args)
		},
		render,
	)
}

type week struct {
	Start     string  `json:"start"`
	DistanceM float64 `json:"distance_m"`
}

// Part weeks at either end are widened to whole Monday–Sunday weeks, as a
// partial total would read as a bad week.
func parseArgs(args []string) (firstMonday, lastMonday time.Time, err error) {
	if len(args) != 2 {
		return time.Time{}, time.Time{},
			errors.New("runningweeks requires 2 arguments (start_date, end_date) in YYYY-MM-DD format")
	}

	start, err := time.Parse("2006-01-02", args[0])
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid start date: %s (expected YYYY-MM-DD)", args[0])
	}

	end, err := time.Parse("2006-01-02", args[1])
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid end date: %s (expected YYYY-MM-DD)", args[1])
	}

	if end.Before(start) {
		return time.Time{}, time.Time{}, errors.New("runningweeks end date is before its start date")
	}

	return startOfWeek(start), startOfWeek(end), nil
}

func retrieve(ctx context.Context, client *http.Client, args []string) (shortcodes.Result[[]week], error) {
	firstMonday, lastMonday, err := parseArgs(args)
	if err != nil {
		return shortcodes.Result[[]week]{}, err
	}
	endExclusive := lastMonday.AddDate(0, 0, 7)

	days, err := workouts.ActivityDays(
		ctx,
		client,
		firstMonday.Format("2006-01-02"),
		endExclusive.Format("2006-01-02"),
		"run",
	)
	if err != nil {
		return shortcodes.Result[[]week]{}, fmt.Errorf("failed to fetch activity days: %w", err)
	}

	var weeks []week
	index := map[string]int{}
	for monday := firstMonday; monday.Before(endExclusive); monday = monday.AddDate(0, 0, 7) {
		key := monday.Format("2006-01-02")
		index[key] = len(weeks)
		weeks = append(weeks, week{Start: key})
	}

	for _, day := range days {
		run, ok := day.Groups["run"]
		if !ok {
			continue
		}
		date, err := time.Parse("2006-01-02", day.Date)
		if err != nil {
			return shortcodes.Result[[]week]{}, fmt.Errorf("invalid activity day date: %s", day.Date)
		}
		i, ok := index[startOfWeek(date).Format("2006-01-02")]
		if !ok {
			continue
		}
		// Count the run group's gait-classified running distance, so a run's
		// walking warmup and cooldown don't inflate the week.
		dist := run.DistanceM
		if run.RunDistanceM != nil {
			dist = *run.RunDistanceM
		}
		weeks[i].DistanceM += dist
	}

	return shortcodes.Result[[]week]{
		Data:      weeks,
		RefreshAt: shortcodes.RefreshUntil(refreshFrequency, endExclusive.AddDate(0, 0, 1)),
	}, nil
}

func render(args []string, weeks []week, _ *shortcodes.Context) (string, error) {
	if _, _, err := parseArgs(args); err != nil {
		return "", err
	}
	return renderTemplate(buildData(weeks))
}

func startOfWeek(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	t = time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return t.AddDate(0, 0, -((int(t.Weekday()) - int(time.Monday) + 7) % 7))
}
