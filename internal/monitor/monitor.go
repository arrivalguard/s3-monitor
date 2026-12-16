package monitor

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"
)

type Status string

const (
	OK           Status = "OK"
	Waiting      Status = "WAITING"
	NotScheduled Status = "NOT_SCHEDULED"
	Missing      Status = "MISSING"
	Incomplete   Status = "INCOMPLETE"
	Stale        Status = "STALE"
	Late         Status = "LATE"
	Error        Status = "ERROR"
)

type Object struct {
	Key          string
	Size         int64
	LastModified time.Time
}

type Lister interface {
	List(ctx context.Context, feed Feed, prefix string, visit func(Object) error) error
}

type Result struct {
	Feed          string     `json:"feed"`
	Bucket        string     `json:"bucket"`
	Prefix        string     `json:"prefix"`
	DeliveryDate  string     `json:"delivery_date"`
	Deadline      time.Time  `json:"deadline_with_grace"`
	Status        Status     `json:"status"`
	ExpectedCount int        `json:"expected_count"`
	Matched       int        `json:"matched"`
	Qualifying    int        `json:"qualifying"`
	StaleCount    int        `json:"stale_count"`
	Undersize     int        `json:"undersize_count"`
	CompletedAt   *time.Time `json:"completed_at,omitempty"`
	Detail        string     `json:"detail"`
}

// Evaluate checks one daily delivery window. The default date is today's
// calendar date in each feed's timezone; an explicit date checks a backfill.
// It reports observable S3 metadata, not the original arrival time of an overwrite.
func Evaluate(ctx context.Context, lister Lister, f Feed, now time.Time, date string) Result {
	r := Result{Feed: f.Name, Bucket: f.Bucket, ExpectedCount: f.MinCount, Status: Error}
	if err := f.validate(); err != nil {
		r.Detail = err.Error()
		return r
	}
	r.ExpectedCount = f.MinCount
	loc, _ := time.LoadLocation(f.Timezone)
	if date == "" {
		date = now.In(loc).Format(DateLayout)
	}
	r.DeliveryDate = date
	day, err := time.ParseInLocation(DateLayout, date, loc)
	if err != nil {
		r.Detail = fmt.Sprintf("invalid delivery date: %v", err)
		return r
	}
	r.Prefix = strings.ReplaceAll(f.Prefix, "{date}", date)
	clock, _ := time.Parse("15:04", f.Deadline)
	due := time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), 0, 0, loc)
	// Fail explicitly rather than silently shift a nonexistent local DST time.
	if due.In(loc).Format("15:04") != f.Deadline {
		r.Detail = "deadline does not exist on this date in the configured timezone (DST)"
		return r
	}
	r.Deadline = due.Add(time.Duration(f.GraceMinutes) * time.Minute)
	if len(f.Weekdays) > 0 {
		allowed := false
		for _, d := range f.Weekdays {
			if d == day.Weekday().String()[:3] {
				allowed = true
			}
		}
		if !allowed {
			r.Status, r.Detail = NotScheduled, "no delivery scheduled for this weekday"
			return r
		}
	}
	if now.Before(r.Deadline) {
		r.Status, r.Detail = Waiting, "delivery deadline plus grace has not passed"
		return r
	}
	// Keep one timestamp per qualifying unique key. De-duplicate defensively.
	var arrived []time.Time
	seen := map[string]bool{}
	err = lister.List(ctx, f, r.Prefix, func(o Object) error {
		if !strings.HasPrefix(o.Key, r.Prefix) {
			return fmt.Errorf("S3 returned a key outside the requested prefix")
		}
		relative := strings.TrimPrefix(o.Key, r.Prefix)
		if strings.HasPrefix(relative, "/") {
			relative = relative[1:]
		}
		// S3 folder marker objects are not deliveries.
		if strings.HasSuffix(o.Key, "/") {
			return nil
		}
		matched, err := path.Match(f.Pattern, relative)
		if err != nil {
			return err
		}
		if !matched || seen[o.Key] {
			return nil
		}
		seen[o.Key] = true
		if o.LastModified.IsZero() || o.Size < 0 {
			return fmt.Errorf("S3 returned invalid object metadata")
		}
		r.Matched++
		if o.LastModified.Before(day) {
			r.StaleCount++
			return nil
		}
		if o.LastModified.After(now) {
			// An object appearing after the snapshot instant cannot prove a delivery
			// existed at that point; leave it out of the count.
			return nil
		}
		if o.Size < *f.MinBytes {
			r.Undersize++
			return nil
		}
		r.Qualifying++
		arrived = append(arrived, o.LastModified)
		return nil
	})
	if err != nil {
		r.Detail = fmt.Sprintf("could not complete S3 listing: %v", err)
		return r
	}
	switch {
	case r.Matched == 0:
		r.Status, r.Detail = Missing, "no matching object keys found"
	case r.Qualifying >= f.MinCount:
		sort.Slice(arrived, func(i, j int) bool { return arrived[i].Before(arrived[j]) })
		completed := arrived[f.MinCount-1]
		r.CompletedAt = &completed
		if completed.After(r.Deadline) {
			r.Status, r.Detail = Late, "enough qualifying objects exist, but observed completion was after deadline"
		} else {
			r.Status, r.Detail = OK, "expected number of qualifying objects observed by deadline"
		}
	case r.StaleCount == r.Matched:
		r.Status, r.Detail = Stale, "all matching objects were last modified before the delivery date"
	default:
		r.Status, r.Detail = Incomplete, "too few qualifying objects (count, freshness, or size)"
	}
	return r
}

func ExitCode(results []Result) int {
	code := 0
	for _, r := range results {
		switch r.Status {
		case OK, Waiting, NotScheduled:
		case Missing, Stale, Late, Incomplete:
			if code == 0 {
				code = 1
			}
		default:
			return 2
		}
	}
	return code
}
