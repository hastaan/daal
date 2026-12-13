package fieldprobe

import "time"

// The run allowance (specs/field-probe-v2.md §2): one run per network
// per 6 hours, three per day in all. The engine enforces it, not the
// page. The history is the engine's own (encrypted at rest beside the
// result); network keys are the engine's hashed network ids.

const (
	PerNetworkGap = 6 * time.Hour
	PerDay        = 3
	ResultTTL     = 7 * 24 * time.Hour
)

// History is the record of past runs.
type History struct {
	Runs []HistoryRun `json:"runs"`
}

// HistoryRun is one past run: the hashed network and the hour it began,
// rounded UP to the hour (no second-precision time sits beside a
// network id, even encrypted; rounding up keeps the allowance at least
// as strict as stated).
type HistoryRun struct {
	Net string `json:"net"`
	At  int64  `json:"at"`
}

// Allowance is one rule of the run allowance.
type Allowance struct {
	PerNetwork time.Duration
	PerDay     int
	// Round: a run's time is kept rounded UP to this (an hour normally:
	// no finer time sits beside a network id, even encrypted).
	Round time.Duration
}

// NormalAllowance is the rule of every phone whose test mode is off.
var NormalAllowance = Allowance{PerNetwork: PerNetworkGap, PerDay: PerDay, Round: time.Hour}

// TestAllowance is test mode's relaxed rule (specs/field-test-v1.md §2.4):
// for the A/B history always, for the C history only when the Test relay
// is separate. Times are kept to 5 minutes, so a 20-minute gap means 20
// to 25 minutes.
var TestAllowance = Allowance{PerNetwork: 20 * time.Minute, PerDay: 12, Round: 5 * time.Minute}

// Allow says whether a run may start now on net, and if not, when
// (NormalAllowance).
func (h History) Allow(net string, now time.Time) (bool, time.Duration) {
	return h.AllowWith(net, now, NormalAllowance)
}

// AllowWith is Allow under the given rule.
func (h History) AllowWith(net string, now time.Time, al Allowance) (bool, time.Duration) {
	perDay, gap := al.PerDay, al.PerNetwork
	var day int
	var wait time.Duration
	for _, r := range h.Runs {
		at := time.Unix(r.At, 0)
		age := now.Sub(at)
		if age < 0 {
			age = 0
		}
		if age < 24*time.Hour {
			day++
			if w := 24*time.Hour - age; day >= perDay && (wait == 0 || w < wait) {
				wait = w
			}
		}
		if r.Net == net && age < gap {
			if w := gap - age; w > wait {
				wait = w
			}
		}
	}
	if day >= perDay || wait > 0 {
		return false, wait
	}
	return true, 0
}

// Note records a run and forgets those older than a day.
func (h *History) Note(net string, now time.Time) { h.NoteWith(net, now, NormalAllowance) }

// NoteWith is Note with the rule's rounding.
func (h *History) NoteWith(net string, now time.Time, al Allowance) {
	kept := h.Runs[:0]
	for _, r := range h.Runs {
		if now.Sub(time.Unix(r.At, 0)) < 24*time.Hour {
			kept = append(kept, r)
		}
	}
	h.Runs = append(kept, HistoryRun{Net: net, At: ceilTo(now, al.Round).Unix()})
}

// CeilHour rounds t up to the next whole hour (t itself if it is one).
func CeilHour(t time.Time) time.Time {
	f := t.Truncate(time.Hour)
	if f.Equal(t) {
		return f
	}
	return f.Add(time.Hour)
}

// ceilTo rounds t up to a multiple of d (an hour when d is not set).
func ceilTo(t time.Time, d time.Duration) time.Time {
	if d <= 0 {
		d = time.Hour
	}
	f := t.Truncate(d)
	if f.Equal(t) {
		return f
	}
	return f.Add(d)
}
