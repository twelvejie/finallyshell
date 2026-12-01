package cloudsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestBeside(t *testing.T) {
	g := Beside(&Gist{Token: "t", ID: "g1"}, ActivityFileName).(*Gist)
	if g.File != ActivityFileName || g.ID != "g1" || g.Token != "t" || g.file() != ActivityFileName {
		t.Errorf("gist %+v", g)
	}
	if (&Gist{}).file() != FileName {
		t.Error("a gist's file is FileName by default")
	}
	w := Beside(&WebDAV{URL: "https://dav.example/sync/", User: "u"}, ActivityFileName).(*WebDAV)
	if u, _ := w.fileURL(); u != "https://dav.example/sync/"+ActivityFileName {
		t.Errorf("webdav %s", u)
	}
	for key, want := range map[string]string{"": ActivityFileName, "x.json": ActivityFileName, "/a/b/x.json": "a/b/" + ActivityFileName} {
		if s := Beside(&S3{Key: key}, ActivityFileName).(*S3); s.Key != want {
			t.Errorf("s3 key %q: %q, want %q", key, s.Key, want)
		}
	}
	if Beside(&memRemote{}, "x") != nil {
		t.Error("an unknown remote")
	}
}

func entry(id string, date time.Time, hosts ...string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"id": id, "date": date, "hosts": hosts, "steps": []any{map[string]any{"summary": id}}})
	return b
}

func ids(entries []json.RawMessage) string {
	var out []string
	for _, e := range entries {
		out = append(out, idOf(e))
	}
	return strings.Join(out, ",")
}

func TestPruneActivity(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var es []json.RawMessage
	for i := range 5 {
		es = append(es, entry(fmt.Sprint("a", i), now.Add(-time.Duration(i)*time.Hour), "h1"))
	}
	es = append(es, entry("both", now.Add(-10*time.Hour), "h1", "h2"), entry("old", now.Add(-100*24*time.Hour), "h2"))
	got := PruneActivity(es, ActivityLimits{PerHost: 3, MaxAge: 90 * 24 * time.Hour}, now)
	// h1 keeps a0..a2; "both" stays for h2; "old" is past 90 days.
	if ids(got) != "a0,a1,a2,both" {
		t.Errorf("kept %s", ids(got))
	}
	if ids(PruneActivity(nil, DefaultActivityLimits, now)) != "" {
		t.Error("nil")
	}
}

// Two devices sync their logs through one file: each gets the other's
// entries, a deletion by pruning on one is not undone, and neither
// device's file holds anything the payload did not give it.
func TestSyncActivity(t *testing.T) {
	r := &memRemote{}
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	a1 := entry("x1", now.Add(-time.Hour), "h1")
	res, err := SyncActivity(context.Background(), ActivityRequest{Remote: r, Password: "pw", Local: []json.RawMessage{a1}, Device: "mac", Now: clock})
	if err != nil || !res.Uploaded || res.Changed || ids(res.Entries) != "x1" {
		t.Fatalf("first: %+v %v", res, err)
	}
	baseA := res.Envelope
	// Device B has its own entry.
	b1 := entry("y1", now.Add(-30*time.Minute), "h1")
	res, err = SyncActivity(context.Background(), ActivityRequest{Remote: r, Password: "pw", Local: []json.RawMessage{b1}, Device: "pc", Now: clock})
	if err != nil || !res.Changed || ids(res.Entries) != "y1,x1" {
		t.Fatalf("second: %s %v", ids(res.Entries), err)
	}
	// A again, with a new one: gets B's, keeps its own.
	a2 := entry("x2", now, "h2")
	res, err = SyncActivity(context.Background(), ActivityRequest{Remote: r, Password: "pw", Local: []json.RawMessage{a1, a2}, Base: baseA, Device: "mac", Now: clock})
	if err != nil || ids(res.Entries) != "x1,x2,y1" {
		t.Fatalf("third: %s %v", ids(res.Entries), err)
	}
	// Up to date: nothing written.
	puts := r.puts
	res, err = SyncActivity(context.Background(), ActivityRequest{Remote: r, Password: "pw", Local: res.Entries, Base: res.Envelope, Now: clock})
	if err != nil || res.Uploaded || res.Changed || r.puts != puts {
		t.Errorf("up to date: %+v %v", res, err)
	}
	// The file is encrypted.
	if strings.Contains(string(r.data), "x1") || strings.Contains(string(r.data), "h1") {
		t.Error("the activity file is not encrypted")
	}
	// Wrong password, a sync file in its place, a newer file.
	if _, err := SyncActivity(context.Background(), ActivityRequest{Remote: r, Password: "no", Now: clock}); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("wrong password: %v", err)
	}
	newer, _ := json.Marshal(ActivityPayload{Schema: ActivitySchema + 1})
	env, _ := Seal("pw", newer, nil)
	if _, err := SyncActivity(context.Background(), ActivityRequest{Remote: &memRemote{data: env}, Password: "pw", Now: clock}); !errors.Is(err, ErrNewerFormat) {
		t.Errorf("newer: %v", err)
	}
	// A conflict on the write is tried again.
	cr := &memRemote{}
	cr.onGet = func() {
		cr.onGet = nil
		cr.data, _ = Seal("pw", mustJSON(ActivityPayload{Schema: 1, Entries: []json.RawMessage{entry("z", now, "h3")}}), nil)
		cr.ver++
	}
	cr.data, _ = Seal("pw", mustJSON(ActivityPayload{Schema: 1, Entries: []json.RawMessage{}}), nil)
	res, err = SyncActivity(context.Background(), ActivityRequest{Remote: cr, Password: "pw", Local: []json.RawMessage{a1}, Now: clock})
	if err != nil || ids(res.Entries) != "x1,z" {
		t.Errorf("after a conflict: %s %v", ids(res.Entries), err)
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
