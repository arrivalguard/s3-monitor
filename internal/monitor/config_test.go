package monitor

import (
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	const base = `{"name":"daily","bucket":"example","prefix":"x/{date}/","deadline":"07:30"}`
	c, err := Load(strings.NewReader(`{"feeds":[` + base + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	f := c.Feeds[0]
	if f.MinCount != 1 || f.MinBytes == nil || *f.MinBytes != 1 || f.Timezone != "UTC" || f.Pattern != "*" {
		t.Fatalf("%+v", f)
	}
	cases := []string{
		`{}`,
		`{"feeds":[` + base + `,` + base + `]}`,
		`{"feeds":[` + base + `]} {}`,
		`{"feeds":[` + strings.Replace(base, `"07:30"`, `"7:30"`, 1) + `]}`,
		`{"feeds":[` + strings.Replace(base, `{date}`, `{bad}`, 1) + `]}`,
		`{"feeds":[` + strings.TrimSuffix(base, "}") + `,"timezone":"Not/AZone"}]}`,
		`{"feeds":[` + strings.TrimSuffix(base, "}") + `,"pattern":"["}]}`,
		`{"feeds":[` + strings.TrimSuffix(base, "}") + `,"min_bytes":-1}]}`,
		`{"feeds":[` + strings.TrimSuffix(base, "}") + `,"typo":true}]}`,
	}
	for _, raw := range cases {
		if _, err := Load(strings.NewReader(raw)); err == nil {
			t.Errorf("accepted invalid config %s", raw)
		}
	}
}

func TestLiteralZeroBytes(t *testing.T) {
	c, err := Load(strings.NewReader(`{"feeds":[{"name":"empty","bucket":"example","prefix":"x/","deadline":"00:00","min_bytes":0}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if *c.Feeds[0].MinBytes != 0 {
		t.Fatalf("zero bytes should be allowed explicitly")
	}
}
