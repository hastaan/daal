package freshness

// publish.go uploads one signed document to every mirror.
//
// The rule this file enforces is the publish-time half of the
// no-single-URL contract: a pack promises N endpoints, so a
// publish that lands on one of them has quietly downgraded every
// recipient to a single point of failure while reporting success.
// PublishAll therefore treats "fewer than MinMirrors targets
// accepted the write" as an error, and returns the per-target
// detail alongside it so the operator can see WHICH provider is
// refusing rather than being told "publish failed".

import (
	"context"
	"errors"
	"fmt"
)

// ErrPublishDegraded is returned when fewer than MinMirrors
// targets accepted the document. The per-target results are still
// returned: the document IS live wherever it succeeded, and the
// operator needs to know that as much as they need to know about
// the failure.
var ErrPublishDegraded = errors.New("freshness: publish landed on fewer than the required number of mirrors")

// Target pairs a provider label with its uploader. The label must
// match the one used in the pack's MirrorSet, or the recipient
// will be polling a URL nobody is writing to.
type Target struct {
	Provider Provider
	Backend  Backend
}

// PublishResult is one target's outcome.
//
// Sent and Answered say how far a failed upload got, so the caller can
// tell "this mirror surely does not hold the document" from "it may":
//
//	ok                          the mirror took it (sent, answered)
//	sent:false                  failed before the request that stores it
//	sent:true,  answered:true   the mirror answered with a refusal
//	sent:true,  answered:false  no answer heard: the mirror may hold it
//
// Both are always written. A reader that gets neither (an older helper)
// must read a failed row as "may hold".
type PublishResult struct {
	Provider Provider `json:"provider"`
	URL      string   `json:"url"`
	OK       bool     `json:"ok"`
	Error    string   `json:"error,omitempty"`
	Sent     bool     `json:"sent"`
	Answered bool     `json:"answered"`
	// PackInside is set only for a backend that can carry the pack
	// beside the document (PackCarrier): whether the container it
	// built for this upload held the pack. Left out for every other
	// backend. A reader that gets no member (an older helper) must
	// read it as "not inside".
	PackInside *bool `json:"pack_inside,omitempty"`
}

// PackCarrier is a backend whose upload may carry the signed pack beside
// the document (the Google channel). PackInside answers for the last Put.
type PackCarrier interface {
	PackInside() bool
}

// PutStage says how far a failed Put got.
type PutStage int

const (
	// PutNotSent: failed before the request that stores the document.
	PutNotSent PutStage = iota + 1
	// PutRefused: that request was answered, and the answer was a
	// refusal. The mirror did not store the document.
	PutRefused
)

// PutError is a backend's failed Put with how far it got. A backend
// that returns any other error is read as "sent, no answer heard", the
// safe side: the mirror may hold the document.
type PutError struct {
	Stage PutStage
	Err   error
}

func (e *PutError) Error() string { return e.Err.Error() }
func (e *PutError) Unwrap() error { return e.Err }

// NotSent marks err as a failure before the storing request was sent.
// nil stays nil.
func NotSent(err error) error {
	if err == nil {
		return nil
	}
	return &PutError{Stage: PutNotSent, Err: err}
}

// Refused marks err as a refusal the mirror answered with. nil stays nil.
func Refused(err error) error {
	if err == nil {
		return nil
	}
	return &PutError{Stage: PutRefused, Err: err}
}

// putStage maps a Put error to (sent, answered).
func putStage(err error) (sent, answered bool) {
	if err == nil {
		return true, true
	}
	var pe *PutError
	if errors.As(err, &pe) {
		switch pe.Stage {
		case PutNotSent:
			return false, false
		case PutRefused:
			return true, true
		}
	}
	return true, false
}

// PublishAll uploads body to every target.
//
// Every target is attempted even after one fails — a partial
// outage on R2 must not stop the GitHub Pages copy from going up,
// because the copy that goes up is the one a censored recipient
// will reach.
//
// Ordering note: the write order is the caller's slice order and
// is NOT a ranking. Mirrors are inconsistent by construction (GH
// Pages lags its API write by a build cycle), so a recipient will
// routinely see two different documents from two mirrors within
// the same minute. That is safe precisely because the recipient
// keeps a sequence high-water mark: a lagging mirror serves an
// older sequence, which is accepted-but-ignored rather than
// treated as an instruction to roll back.
func PublishAll(ctx context.Context, body []byte, targets []Target) ([]PublishResult, error) {
	if len(body) == 0 {
		return nil, errors.New("freshness: empty document body")
	}
	providers := make([]Provider, 0, len(targets))
	for _, t := range targets {
		providers = append(providers, t.Provider)
	}
	// The floor: MinMirrors, or one appsscript target alone (D-3,
	// MeetsMirrorFloor). The same floor applies to the successes.
	floor := MinMirrors
	if len(targets) == 1 && MeetsMirrorFloor(providers) {
		floor = 1
	}
	if len(targets) < floor {
		return nil, fmt.Errorf("%w: %d target(s) configured, need %d",
			ErrTooFewMirrors, len(targets), MinMirrors)
	}
	seen := map[Provider]bool{}
	results := make([]PublishResult, 0, len(targets))
	ok := 0
	for _, t := range targets {
		if t.Backend == nil {
			return nil, fmt.Errorf("freshness: target %q has no backend", t.Provider)
		}
		if seen[t.Provider] {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateProvider, t.Provider)
		}
		seen[t.Provider] = true
		res := PublishResult{Provider: t.Provider, URL: t.Backend.PublicURL()}
		err := t.Backend.Put(ctx, body)
		res.Sent, res.Answered = putStage(err)
		if pc, ok := t.Backend.(PackCarrier); ok {
			inside := pc.PackInside()
			res.PackInside = &inside
		}
		if err != nil {
			// The error string may carry a provider response body.
			// It is shown to the operator on their own machine and
			// never leaves it; the URL is not logged anywhere else.
			res.Error = err.Error()
		} else {
			res.OK = true
			ok++
		}
		results = append(results, res)
	}
	if ok < floor {
		return results, fmt.Errorf("%w: %d of %d succeeded", ErrPublishDegraded, ok, len(targets))
	}
	return results, nil
}
