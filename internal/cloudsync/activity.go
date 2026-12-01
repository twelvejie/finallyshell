package cloudsync

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// ActivitySchema is the version of the activity file this build writes.
const ActivitySchema = 1

// ActivityPayload is what the activity file holds, encrypted as the sync
// file is: the coding agents' activity log entries, each a JSON object
// with an "id", a "date" (RFC 3339) and its "hosts" (their IDs).
type ActivityPayload struct {
	Schema    int               `json:"schema"`
	Device    string            `json:"device,omitempty"`
	UpdatedAt time.Time         `json:"updatedAt,omitzero"`
	Entries   []json.RawMessage `json:"entries"`
}

// ActivityLimits is what the log keeps: at most PerHost entries per host,
// none older than MaxAge.
type ActivityLimits struct {
	PerHost int
	MaxAge  time.Duration
}

// DefaultActivityLimits: 100 entries per host, 90 days.
var DefaultActivityLimits = ActivityLimits{PerHost: 100, MaxAge: 90 * 24 * time.Hour}

// ActivityRequest is one sync of the activity log.
type ActivityRequest struct {
	Remote   Remote
	Password string
	Local    []json.RawMessage
	// Base is the activity file this device last synced, nil for none.
	Base   []byte
	Device string
	Now    func() time.Time
	Limits ActivityLimits
}

// ActivityResult is what an activity sync did.
type ActivityResult struct {
	// Entries are the merged entries, pruned: this device's log now.
	Entries []json.RawMessage
	// Envelope is the file the remote now has: the next Base.
	Envelope []byte
	Uploaded bool
	// Changed: Entries differ from Local.
	Changed bool
}

// SyncActivity reads the activity file, merges it with the local entries
// three ways by ID, as hosts are merged, prunes the result and writes it
// back when the remote lacks something.
func SyncActivity(ctx context.Context, req ActivityRequest) (*ActivityResult, error) {
	now := req.Now
	if now == nil {
		now = time.Now
	}
	if req.Limits == (ActivityLimits{}) {
		req.Limits = DefaultActivityLimits
	}
	var err error
	for range maxAttempts {
		var res *ActivityResult
		res, err = syncActivityOnce(ctx, req, now)
		if !errors.Is(err, ErrConflict) {
			return res, err
		}
	}
	return nil, err
}

func syncActivityOnce(ctx context.Context, req ActivityRequest, now func() time.Time) (*ActivityResult, error) {
	local := PruneActivity(req.Local, req.Limits, now())
	data, v, err := req.Remote.Get(ctx)
	if errors.Is(err, ErrNotFound) {
		return uploadActivity(ctx, req, local, req.Local, nil, nil, now)
	}
	if err != nil {
		return nil, err
	}
	remote, err := openActivity(req.Password, data)
	if err != nil {
		return nil, err
	}
	var base []json.RawMessage
	if req.Base != nil {
		if b, err := openActivity(req.Password, req.Base); err == nil {
			base = b.Entries
		}
	}
	merged, _ := mergeItems(base, local, remote.Entries)
	merged = PruneActivity(merged, req.Limits, now())
	if sameItems(merged, remote.Entries) {
		return &ActivityResult{Entries: remote.Entries, Envelope: data, Changed: !sameItems(remote.Entries, req.Local)}, nil
	}
	return uploadActivity(ctx, req, merged, req.Local, data, &v, now)
}

func uploadActivity(ctx context.Context, req ActivityRequest, entries, local []json.RawMessage, prevData []byte, prev *Version, now func() time.Time) (*ActivityResult, error) {
	if entries == nil {
		entries = []json.RawMessage{}
	}
	p := ActivityPayload{Schema: ActivitySchema, Device: req.Device, UpdatedAt: now().UTC(), Entries: entries}
	plain, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	env, err := Seal(req.Password, plain, prevData)
	if err != nil {
		return nil, err
	}
	if _, err := req.Remote.Put(ctx, env, prev); err != nil {
		return nil, err
	}
	return &ActivityResult{Entries: entries, Envelope: env, Uploaded: true, Changed: !sameItems(entries, local)}, nil
}

func openActivity(password string, data []byte) (*ActivityPayload, error) {
	plain, err := Open(password, data)
	if err != nil {
		return nil, err
	}
	var p ActivityPayload
	if err := json.Unmarshal(plain, &p); err != nil || p.Schema < 1 {
		return nil, ErrNotEnvelope
	}
	if p.Schema > ActivitySchema {
		return nil, ErrNewerFormat
	}
	return &p, nil
}

// activityMeta is what pruning reads of an entry.
type activityMeta struct {
	ID    string    `json:"id"`
	Date  time.Time `json:"date"`
	Hosts []string  `json:"hosts"`
}

// PruneActivity drops the entries older than l.MaxAge, and keeps, for
// each host, its l.PerHost newest; an entry stays while any of its hosts
// keeps it. The rest keep their order.
func PruneActivity(entries []json.RawMessage, l ActivityLimits, now time.Time) []json.RawMessage {
	metas := make([]activityMeta, len(entries))
	keep := make([]bool, len(entries))
	var order []int
	for i, e := range entries {
		json.Unmarshal(e, &metas[i])
		if l.MaxAge > 0 && !metas[i].Date.IsZero() && now.Sub(metas[i].Date) > l.MaxAge {
			continue
		}
		order = append(order, i)
	}
	// Newest first, so each host's first PerHost are its newest.
	slices.SortStableFunc(order, func(a, b int) int { return metas[b].Date.Compare(metas[a].Date) })
	count := map[string]int{}
	for _, i := range order {
		if len(metas[i].Hosts) == 0 {
			keep[i] = l.PerHost <= 0 || count[""] < l.PerHost
			count[""]++
			continue
		}
		for _, h := range metas[i].Hosts {
			if l.PerHost <= 0 || count[h] < l.PerHost {
				keep[i] = true
			}
			count[h]++
		}
	}
	out := []json.RawMessage{}
	for i, e := range entries {
		if keep[i] {
			out = append(out, e)
		}
	}
	return out
}
