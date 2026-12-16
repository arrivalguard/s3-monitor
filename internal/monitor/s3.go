package monitor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// AWSCLI uses the user's AWS CLI v2 credential chain. It never reads object
// bodies, stores credentials, invokes a shell, or sends data to ArrivalGuard.
type AWSCLI struct {
	Run func(context.Context, ...string) ([]byte, error)
}

func execute(ctx context.Context, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, "aws", args...)
	command.Env = append(os.Environ(), "AWS_PAGER=", "AWS_CLI_AUTO_PROMPT=off")
	var stderr bytes.Buffer
	command.Stderr = &stderr
	out, err := command.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		msg := strings.Join(strings.Fields(stderr.String()), " ")
		if len(msg) > 600 {
			msg = msg[:600] + "..."
		}
		if msg != "" {
			return nil, fmt.Errorf("aws: %w: %s", err, msg)
		}
		return nil, fmt.Errorf("aws: %w (install AWS CLI v2 and configure credentials)", err)
	}
	return out, nil
}

type page struct {
	Contents []struct {
		Key          *string    `json:"Key"`
		Size         *int64     `json:"Size"`
		LastModified *time.Time `json:"LastModified"`
	} `json:"Contents"`
	IsTruncated           *bool  `json:"IsTruncated"`
	NextContinuationToken string `json:"NextContinuationToken"`
}

func (a AWSCLI) List(ctx context.Context, f Feed, prefix string, visit func(Object) error) error {
	run := a.Run
	if run == nil {
		run = execute
	}
	var token string
	tokens := map[string]bool{}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Equals syntax keeps S3 key prefixes and continuation tokens opaque even
		// when they start with a dash. The AWS service pagination token is used,
		// not the AWS CLI's synthetic --starting-token.
		args := []string{"s3api", "list-objects-v2", "--bucket=" + f.Bucket,
			"--prefix=" + prefix, "--max-keys=1000", "--output=json",
			"--no-paginate", "--no-cli-pager", "--no-cli-auto-prompt"}
		if f.Region != "" {
			args = append(args, "--region="+f.Region)
		}
		if f.Profile != "" {
			args = append(args, "--profile="+f.Profile)
		}
		if token != "" {
			args = append(args, "--continuation-token="+token)
		}
		out, err := run(ctx, args...)
		if err != nil {
			return err
		}
		var p page
		if err := json.Unmarshal(out, &p); err != nil {
			return fmt.Errorf("invalid AWS CLI response: %w", err)
		}
		if p.IsTruncated == nil {
			return fmt.Errorf("AWS CLI response missing IsTruncated")
		}
		for _, obj := range p.Contents {
			if obj.Key == nil || obj.Size == nil || obj.LastModified == nil {
				return fmt.Errorf("AWS CLI response missing object metadata")
			}
			if err := visit(Object{Key: *obj.Key, Size: *obj.Size, LastModified: *obj.LastModified}); err != nil {
				return err
			}
		}
		if !*p.IsTruncated {
			return nil
		}
		token = p.NextContinuationToken
		if token == "" || tokens[token] {
			return fmt.Errorf("AWS returned a missing or repeated continuation token")
		}
		tokens[token] = true
	}
}
