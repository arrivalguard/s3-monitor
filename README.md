# ArrivalGuard S3 Monitor

**Know when an expected S3 file didn't arrive — before downstream jobs fail.**

Free, open-source Go CLI for daily file delivery checks. Check expected object
keys, deadlines, minimum file count, freshness and size using S3 metadata only.
Run it on your machine, from cron, or as a step in your existing data pipeline.

*No ArrivalGuard account, no telemetry, no object downloads.*

[Generate a configuration in your browser](https://arrivalguard.io/tools/s3-config-generator?utm_source=github&utm_medium=opensource&utm_campaign=s3_monitor)
| [Download the v0.1.0 release](https://github.com/arrivalguard/s3-monitor/releases/tag/v0.1.0)
| [Read the guides](https://arrivalguard.io/guides?utm_source=github&utm_medium=opensource&utm_campaign=s3_monitor)

Looking for managed monitoring instead of running checks yourself? Explore
[ArrivalGuard's interactive demo and early-access waitlist](https://arrivalguard.io/?utm_source=github&utm_medium=opensource&utm_campaign=s3_monitor).

## Quick start

Requirements: Go 1.27+ (use a maintained Go release), AWS CLI v2 on PATH,
and an AWS identity permitted to list the relevant S3 prefix.

Install the versioned release:

```sh
go install github.com/arrivalguard/s3-monitor/cmd/arrivalguard@v0.1.0
arrivalguard --help
```

Use the [free S3 monitoring configuration generator](https://arrivalguard.io/tools/s3-config-generator?utm_source=github&utm_medium=opensource&utm_campaign=s3_monitor)
to define one or more feeds, including local-time deadlines, weekdays, grace
periods, filename patterns, minimum file counts and minimum object sizes.
Download the resulting JSON as `feeds.json`. The generator needs no account or
AWS connection; the configuration is generated in your browser.

Run a check with your configured AWS CLI identity:

```sh
arrivalguard check --config feeds.json --json
```

Alternatively, create the configuration manually from the example below.

Build from this repository instead:

```sh
go build -o arrivalguard ./cmd/arrivalguard
cp examples/feeds.json feeds.json
# Edit feeds.json with your bucket, prefix, expected file pattern and deadline.
./arrivalguard check --config feeds.json
```

For a globally installed binary from the repository, run:

```sh
go install ./cmd/arrivalguard
arrivalguard check --config feeds.json
```

Configure AWS CLI access normally (e.g., an IAM role, SSO profile or standard
environment credential chain). For SSO, log in using the CLI before scheduling
a check. ArrivalGuard does not manage or retain credentials.

## Example configuration

```json
{
  "feeds": [
    {
      "name": "daily-orders",
      "bucket": "example-data-bucket",
      "prefix": "partners/orders/{date}/",
      "pattern": "*.parquet",
      "timezone": "America/New_York",
      "deadline": "07:00",
      "grace_minutes": 15,
      "weekdays": ["Mon", "Tue", "Wed", "Thu", "Fri"],
      "min_count": 2,
      "min_bytes": 1,
      "region": "us-east-1"
    }
  ]
}
```

| Setting | Meaning |
| --- | --- |
| `name` | Unique feed name. |
| `bucket` | S3 bucket name (not an S3 URL). |
| `prefix` | Nonempty literal S3 prefix; optional `{date}` expands to local YYYY-MM-DD. |
| `pattern` | Go path glob relative to the expanded prefix; defaults to `*`. `*` does not cross slashes. Use explicit subdirectories when needed. |
| `timezone` | IANA timezone, default UTC. |
| `deadline` | Daily local delivery deadline, HH:MM in 24-hour format. |
| `grace_minutes` | Additional minutes allowed (0–1440); defaults to 0. |
| `weekdays` | Optional scheduled weekdays (Mon through Sun); omitted/empty means every day. |
| `min_count` | Minimum matching fresh, sufficiently large distinct keys; defaults to 1. |
| `min_bytes` | Minimum size per object; defaults to 1 (explicit 0 allows empty files). |
| `region`, `profile` | Optional AWS CLI overrides; otherwise use its usual configuration. |

Example output (illustrative):

```text
FEED          DATE        STATUS       FILES  DETAIL
daily-orders  2026-12-16  MISSING      0/2    no matching object keys found
inventory     2026-12-16  OK           1/1    expected number of qualifying objects observed by deadline
```

## When to use this tool

- Confirm a vendor's daily S3 delivery before starting downstream ETL.
- Catch a missing, incomplete or stale CSV/Parquet batch after its deadline.
- Run a read-only delivery check from cron, Airflow or an existing pipeline
  without deploying a new service.

S3 object-created notifications are useful for files that arrive. A scheduled
check also detects when nothing arrives. The CLI runs once per invocation;
your scheduler is responsible for repeatedly invoking it and sending alerts.

## Automation

```sh
arrivalguard check --config feeds.json --json
arrivalguard check --config feeds.json --date 2026-12-15 --json
arrivalguard check --config feeds.json --timeout 60s
```

Without `--date`, each feed uses today's calendar date in its configured
timezone. Use an explicit date to check previous delivery windows, including
overnight grace periods. Checks skip AWS requests until the deadline plus grace
and skip unscheduled weekdays. An example hourly cron schedule (configure paths,
AWS credentials and your scheduler's normal failure notification separately):

```cron
7 * * * * /usr/local/bin/arrivalguard check --config /etc/arrivalguard/feeds.json
```

A scheduler can distinguish errors from delivery incidents by exit status:

| Exit code | Meaning |
| --- | --- |
| 0 | OK, WAITING or NOT_SCHEDULED for every feed |
| 1 | One or more MISSING, STALE, INCOMPLETE or LATE deliveries |
| 2 | Configuration, unexpected response, timeout or access/API error; takes precedence over code 1 |

An exit code of 0 before deadline means no incident **yet**, not proof of arrival.
JSON output includes dates, statuses, counts, deadline including grace,
and (when enough objects qualify) the observed completion timestamp.

## What is checked?

* `MISSING`: no keys match the configured prefix and pattern.
* `STALE`: all matching keys were last modified before the delivery date.
* `INCOMPLETE`: fewer than the expected count meet the freshness and size criteria.
* `LATE`: the timestamp of the required number of qualifying keys is after the
  cutoff (deadline plus grace).
* `OK`: enough qualifying keys have modification timestamps at or before the cutoff.
* `WAITING`, `NOT_SCHEDULED`: no listing occurs.
* `ERROR`: a reliable check could not be completed (including a failed later page).

The tool observes current keys and their S3 LastModified times. It cannot
reconstruct initial arrivals after overwrites or deletes, inspect payload
quality, establish checksums, or monitor continuously. It does not store
historical state or deliver alerts itself. Only files last modified on or after
the delivery date qualify; for overnight checks explicitly use the intended
delivery date. During an ambiguous fall-back DST hour, Go's local-time resolution
chooses one occurrence; avoid ambiguous deadlines. A nonexistent spring-forward
local deadline produces an error. Listing can be inconsistent with concurrent
changes; schedule after the expected delivery window and retry operational errors
with appropriate backoff. The check reads all pages under the specified
prefix and stores matched key names and timestamps in process memory; choose
narrow prefixes for large buckets.

## Read-only IAM permissions

The monitor only calls S3 ListObjectsV2 through AWS CLI v2. Use a dedicated
role scoped to permitted buckets and prefixes (example: [IAM policy](examples/iam-policy.json)).
No `s3:GetObject`, `s3:PutObject`, or `s3:DeleteObject` permission is required for
ordinary buckets. AWS may charge for list requests, so avoid frequent
broad scans. This release targets standard S3 buckets.

File and bucket names are not sent to ArrivalGuard. Output and AWS errors may
include bucket, prefix or other identifiers; handle logs appropriately.

## Development

```sh
go test ./...
go vet ./...
go build ./cmd/arrivalguard
```

Unit tests use fake S3 responses; no AWS account required. CI builds and tests
on maintained Go toolchains. The implementation uses only Go's standard library
and invokes the AWS CLI directly without a shell.

## Feedback

Open an issue for bugs or feature requests. Please use fictional bucket names
and omit credentials, actual object contents and private logs.

The CLI is provided under the [MIT license](LICENSE).
[ArrivalGuard](https://arrivalguard.io/?utm_source=github&utm_medium=opensource&utm_campaign=s3_monitor)
is a separate managed-monitoring product in development.
