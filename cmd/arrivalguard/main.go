package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"text/tabwriter"
	"time"

	"github.com/arrivalguard/s3-monitor/internal/monitor"
)

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr, monitor.AWSCLI{}, time.Now))
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "ArrivalGuard — open-source S3 delivery checks")
	fmt.Fprintln(w, "Usage: arrivalguard check --config feeds.json [--date YYYY-MM-DD] [--json] [--timeout 2m]")
	fmt.Fprintln(w, "       arrivalguard version")
	fmt.Fprintln(w, "Exit codes: 0 no incident, 1 delivery incident, 2 configuration or AWS error")
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, lister monitor.Lister, clock func() time.Time) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		usage(stdout)
		return 0
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Fprintln(stdout, version)
		return 0
	}
	if args[0] != "check" {
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		usage(stderr)
		return 2
	}
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	config := fs.String("config", "feeds.json", "path to JSON feed configuration")
	date := fs.String("date", "", "delivery date YYYY-MM-DD (default: today in each feed's timezone)")
	jsonOutput := fs.Bool("json", false, "emit machine-readable JSON")
	timeout := fs.Duration("timeout", 2*time.Minute, "maximum time per feed")
	if err := fs.Parse(args[1:]); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 || *timeout <= 0 {
		fmt.Fprintln(stderr, "unexpected positional arguments or nonpositive timeout")
		return 2
	}
	if *date != "" {
		parsed, err := time.Parse(monitor.DateLayout, *date)
		if err != nil || parsed.Format(monitor.DateLayout) != *date {
			fmt.Fprintln(stderr, "--date must be YYYY-MM-DD")
			return 2
		}
	}
	f, err := os.Open(*config)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	cfg, err := monitor.Load(f)
	f.Close()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	now := clock()
	results := make([]monitor.Result, 0, len(cfg.Feeds))
	for _, feed := range cfg.Feeds {
		feedCtx, cancel := context.WithTimeout(ctx, *timeout)
		if ctx.Err() != nil {
			cancel()
			fmt.Fprintln(stderr, "check interrupted")
			return 2
		}
		results = append(results, monitor.Evaluate(feedCtx, lister, feed, now, *date))
		cancel()
	}
	if *jsonOutput {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(results); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	} else {
		w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "FEED\tDATE\tSTATUS\tFILES\tDETAIL")
		for _, r := range results {
			fmt.Fprintf(w, "%s\t%s\t%s\t%d/%d\t%s\n", r.Feed, r.DeliveryDate, r.Status, r.Qualifying, r.ExpectedCount, r.Detail)
		}
		if err := w.Flush(); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	return monitor.ExitCode(results)
}
