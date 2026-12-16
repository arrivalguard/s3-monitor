package monitor

import (
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
	_ "time/tzdata"
)

const DateLayout = "2006-01-02"

type Config struct {
	Feeds []Feed `json:"feeds"`
}

type Feed struct {
	Name         string   `json:"name"`
	Bucket       string   `json:"bucket"`
	Prefix       string   `json:"prefix"`
	Pattern      string   `json:"pattern"`
	Timezone     string   `json:"timezone"`
	Deadline     string   `json:"deadline"`
	GraceMinutes int      `json:"grace_minutes"`
	Weekdays     []string `json:"weekdays,omitempty"`
	MinCount     int      `json:"min_count"`
	MinBytes     *int64   `json:"min_bytes,omitempty"`
	Region       string   `json:"region,omitempty"`
	Profile      string   `json:"profile,omitempty"`
}

// Load validates the entire configuration before making any AWS calls.
func Load(r io.Reader) (Config, error) {
	var c Config
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return c, fmt.Errorf("decode config: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return c, fmt.Errorf("config must contain exactly one JSON object")
	}
	if len(c.Feeds) == 0 {
		return c, fmt.Errorf("at least one feed is required")
	}
	seen := map[string]bool{}
	for i := range c.Feeds {
		f := &c.Feeds[i]
		if err := f.validate(); err != nil {
			return c, fmt.Errorf("feed %d (%q): %w", i+1, f.Name, err)
		}
		if seen[f.Name] {
			return c, fmt.Errorf("duplicate feed name %q", f.Name)
		}
		seen[f.Name] = true
	}
	return c, nil
}

func (f *Feed) validate() error {
	if strings.TrimSpace(f.Name) == "" || strings.ContainsAny(f.Name, "\r\n\t") {
		return fmt.Errorf("name is required and must be a single line")
	}
	if strings.TrimSpace(f.Bucket) == "" || strings.HasPrefix(f.Bucket, "-") || strings.ContainsAny(f.Bucket, " /\r\n\t") {
		return fmt.Errorf("bucket must be a bucket name, not an S3 URL")
	}
	// Requiring a prefix discourages scanning an entire bucket.
	if strings.TrimSpace(f.Prefix) == "" || strings.ContainsAny(f.Prefix, "\r\n\t") {
		return fmt.Errorf("nonempty prefix is required")
	}
	if strings.ContainsAny(strings.ReplaceAll(f.Prefix, "{date}", ""), "{}") {
		return fmt.Errorf("prefix supports only the {date} placeholder")
	}
	if f.Pattern == "" {
		f.Pattern = "*"
	}
	if _, err := path.Match(f.Pattern, "example"); err != nil {
		return fmt.Errorf("invalid pattern: %w", err)
	}
	if f.Timezone == "" {
		f.Timezone = "UTC"
	}
	if f.Timezone == "Local" {
		return fmt.Errorf("use an explicit IANA timezone, not Local")
	}
	if _, err := time.LoadLocation(f.Timezone); err != nil {
		return fmt.Errorf("invalid timezone %q: %w", f.Timezone, err)
	}
	t, err := time.Parse("15:04", f.Deadline)
	if err != nil || t.Format("15:04") != f.Deadline {
		return fmt.Errorf("deadline must be HH:MM (24-hour local time)")
	}
	if f.GraceMinutes < 0 || f.GraceMinutes > 1440 {
		return fmt.Errorf("grace_minutes must be between 0 and 1440")
	}
	if f.MinCount == 0 {
		f.MinCount = 1
	}
	if f.MinCount < 1 {
		return fmt.Errorf("min_count must be positive")
	}
	if f.MinBytes == nil {
		n := int64(1)
		f.MinBytes = &n
	}
	if *f.MinBytes < 0 {
		return fmt.Errorf("min_bytes must be nonnegative")
	}
	days := map[string]bool{}
	for _, day := range f.Weekdays {
		switch day {
		case "Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun":
		default:
			return fmt.Errorf("invalid weekday %q (use Mon through Sun)", day)
		}
		if days[day] {
			return fmt.Errorf("duplicate weekday %q", day)
		}
		days[day] = true
	}
	// AWS CLI option value validation prevents flag-like inputs.
	for _, v := range []string{f.Region, f.Profile} {
		if strings.HasPrefix(v, "-") || strings.ContainsAny(v, "\r\n\t") {
			return fmt.Errorf("invalid region/profile")
		}
	}
	return nil
}
