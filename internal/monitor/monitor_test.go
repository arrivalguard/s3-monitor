package monitor

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func stamp(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

type fakeLister struct {
	objects []Object
	err     error
	calls   int
	prefix  string
}

func (f *fakeLister) List(_ context.Context, _ Feed, prefix string, visit func(Object) error) error {
	f.calls++
	f.prefix = prefix
	for _, o := range f.objects {
		if err := visit(o); err != nil {
			return err
		}
	}
	return f.err
}

func TestEvaluate(t *testing.T) {
	feed := Feed{Name: "daily", Bucket: "example", Prefix: "reports/{date}/", Pattern: "*.csv", Timezone: "America/New_York", Deadline: "08:00", GraceMinutes: 15, MinCount: 2}
	prefix := "reports/2026-12-16/"
	one := Object{prefix + "one.csv", 10, stamp("2026-12-16T12:00:00Z")}
	two := Object{prefix + "two.csv", 10, stamp("2026-12-16T13:15:00Z")}
	late := Object{prefix + "two.csv", 10, stamp("2026-12-16T13:16:00Z")}
	stale := Object{prefix + "one.csv", 10, stamp("2026-12-16T04:59:59Z")}
	empty := Object{prefix + "two.csv", 0, stamp("2026-12-16T12:01:00Z")}
	ignored := Object{prefix + "readme.txt", 100, stamp("2026-12-16T12:00:00Z")}
	tests := []struct {
		name    string
		now     string
		objects []Object
		err     error
		want    Status
		calls   int
	}{
		{"waiting", "2026-12-16T13:14:59Z", nil, nil, Waiting, 0},
		{"missing", "2026-12-16T13:15:00Z", []Object{ignored}, nil, Missing, 1},
		{"on time", "2026-12-16T13:15:00Z", []Object{two, one}, nil, OK, 1},
		{"late", "2026-12-16T14:00:00Z", []Object{one, late}, nil, Late, 1},
		{"stale", "2026-12-16T14:00:00Z", []Object{stale}, nil, Stale, 1},
		{"undersize", "2026-12-16T14:00:00Z", []Object{one, empty}, nil, Incomplete, 1},
		{"dedup", "2026-12-16T14:00:00Z", []Object{one, one}, nil, Incomplete, 1},
		{"API error overrides partial results", "2026-12-16T14:00:00Z", []Object{one, two}, errors.New("access denied"), Error, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := &fakeLister{objects: tt.objects, err: tt.err}
			r := Evaluate(context.Background(), l, feed, stamp(tt.now), "")
			if r.Status != tt.want || l.calls != tt.calls {
				t.Fatalf("status=%s calls=%d detail=%s", r.Status, l.calls, r.Detail)
			}
			if l.calls > 0 && l.prefix != prefix {
				t.Fatalf("prefix=%q", l.prefix)
			}
			if r.Status == OK && (r.CompletedAt == nil || !r.CompletedAt.Equal(two.LastModified)) {
				t.Fatalf("completion=%v", r.CompletedAt)
			}
		})
	}
}

func TestDateAndSchedule(t *testing.T) {
	f := Feed{Name: "daily", Bucket: "example", Prefix: "reports/{date}/", Timezone: "America/New_York", Deadline: "09:00", Weekdays: []string{"Mon", "Tue", "Wed", "Thu", "Fri"}}
	l := &fakeLister{}
	// UTC Sunday is still Saturday in New York.
	r := Evaluate(context.Background(), l, f, stamp("2026-12-20T01:00:00Z"), "")
	if r.Status != NotScheduled || r.DeliveryDate != "2026-12-19" || l.calls != 0 {
		t.Fatalf("%+v", r)
	}
	r = Evaluate(context.Background(), l, f, stamp("2026-12-20T15:00:00Z"), "2026-12-18")
	if r.Status != Missing || l.prefix != "reports/2026-12-18/" {
		t.Fatalf("%+v", r)
	}
}
func TestMissingDSTDeadline(t *testing.T) {
	f := Feed{Name: "dst", Bucket: "example", Prefix: "x/", Timezone: "America/New_York", Deadline: "02:30"}
	r := Evaluate(context.Background(), &fakeLister{}, f, stamp("2026-03-08T16:00:00Z"), "2026-03-08")
	if r.Status != Error || !strings.Contains(r.Detail, "DST") {
		t.Fatalf("%+v", r)
	}
}
func TestExitCode(t *testing.T) {
	for _, tt := range []struct {
		statuses []Status
		code     int
	}{
		{[]Status{OK, Waiting, NotScheduled}, 0},
		{[]Status{OK, Missing}, 1},
		{[]Status{Late, Error}, 2},
		{[]Status{Error, Incomplete}, 2},
	} {
		rs := []Result{}
		for _, s := range tt.statuses {
			rs = append(rs, Result{Status: s})
		}
		if got := ExitCode(rs); got != tt.code {
			t.Fatalf("%v: %d", tt.statuses, got)
		}
	}
}
