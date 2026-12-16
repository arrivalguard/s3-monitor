package monitor

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestPagination(t *testing.T) {
	calls := 0
	a := AWSCLI{Run: func(_ context.Context, args ...string) ([]byte, error) {
		calls++
		for _, arg := range []string{"--bucket=example", "--prefix=x/", "--no-paginate", "--no-cli-pager", "--profile=work", "--region=us-east-1"} {
			if !slices.Contains(args, arg) {
				t.Fatalf("missing %q", arg)
			}
		}
		switch calls {
		case 1:
			return []byte(`{"IsTruncated":true,"NextContinuationToken":"abc","Contents":[{"Key":"x/a","Size":1,"LastModified":"2026-12-16T00:00:00Z"}]}`), nil
		case 2:
			if !slices.Contains(args, "--continuation-token=abc") {
				t.Fatal("missing continuation token")
			}
			return []byte(`{"IsTruncated":false,"Contents":[{"Key":"x/b","Size":2,"LastModified":"2026-12-16T00:00:00+00:00"}]}`), nil
		default:
			t.Fatalf("unexpected call")
			return nil, nil
		}
	}}
	var objects []Object
	err := a.List(context.Background(), Feed{Bucket: "example", Region: "us-east-1", Profile: "work"}, "x/", func(o Object) error { objects = append(objects, o); return nil })
	if err != nil || calls != 2 || len(objects) != 2 || objects[1].Key != "x/b" {
		t.Fatalf("err=%v calls=%d objects=%v", err, calls, objects)
	}
}

func TestMalformedOrIncompletePage(t *testing.T) {
	for _, body := range []string{
		`not JSON`,
		`{}`,
		`{"IsTruncated":true}`,
		`{"IsTruncated":true,"NextContinuationToken":"repeat"}`,
		`{"IsTruncated":false,"Contents":[{"Key":"x/a"}]}`,
	} {
		a := AWSCLI{Run: func(_ context.Context, _ ...string) ([]byte, error) { return []byte(body), nil }}
		if err := a.List(context.Background(), Feed{Bucket: "example"}, "x/", func(Object) error { return nil }); err == nil {
			t.Errorf("expected failure: %s", body)
		}
	}
}
func TestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a := AWSCLI{Run: func(context.Context, ...string) ([]byte, error) { t.Fatal("unexpected execution"); return nil, nil }}
	if err := a.List(ctx, Feed{}, "x/", func(Object) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
}
