//go:build nofieldtest

package abi

// The field test is not in this build (the `nofieldtest` tag, the default
// of every shipped build; specs/field-test-v1.md §9). The seams core/abi
// calls are inert, the exports answer {"compiled":false,"on":false}, and
// Init deletes any ring, outbox or state a field-test build left behind
// (§1.5). This file does not import core/fieldtest.

import (
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"

	"daal/bundle-go/fieldreport"
	"daal/core/engine"
	"daal/core/refresh"
	"daal/core/routestore"
)

// ftRecovering is read by relaypack_recover.go in both builds.
var ftRecovering atomic.Int32

func fieldTestOn() bool                                    { return false }
func fieldTestQuiesce()                                    {}
func fieldTestMemberRoutes() map[string]bool               { return map[string]bool{} }
func fieldTestNetTestDone(_ *fieldreport.Report, _ string) {}
func fieldTestLogLine(_ string)                            {}
func fieldTestNetTestEnded()                               {}

func (c *Core) fieldTestInit()               { fieldTestWipeLeftovers(c.store) }
func (c *Core) fieldTestShutdown()           {}
func (c *Core) fieldTestReevaluate(_ string) {}

// ftPassMark is a pass's start (nothing here).
type ftPassMark struct{}

func (c *Core) fieldTestPassBegin(_ string) *ftPassMark                            { return nil }
func (c *Core) fieldTestPassEnd(_ *ftPassMark, _ AutoResult, _ []autoObs)          {}
func fieldTestFactsChanged(_ string, _, _ int, _ string)                           {}
func fieldTestStandbyAccepted(_ int, _ bool)                                       {}
func fieldTestRecoveryDone(_, _ string)                                            {}
func (c *Core) fieldTestRecoverySlot(_ recoverTicket, _ []refresh.RelayPackResult) {}
func (c *Core) fieldTestRouteUp(_ string)                                          {}
func fieldTestRouteDown(_ string, _ engine.ProofResult)                            {}
func fieldTestCheckBegin()                                                         {}
func fieldTestCheckEnd()                                                           {}
func (c *Core) fieldTestRouteSet(_ *ftPassMark, _ string, _ connectOutcome, _ string, _ *connectOutcome) {
}

func fieldTestDiagnosticsBlock() map[string]any {
	return map[string]any{"compiled": false, "on": false, "until": "", "queued": 0}
}

// FieldTestStatus is engine_fieldtest_status: not compiled.
func FieldTestStatus() (string, error) {
	if loadedCore() == nil {
		return "", errors.New("abi: not initialized")
	}
	body, _ := json.Marshal(map[string]bool{"compiled": false, "on": false})
	return string(body), nil
}

// FieldTestEvent is engine_fieldtest_event: ignored (1).
func FieldTestEvent(_ string) (int, error) {
	if loadedCore() == nil {
		return -1, errors.New("abi: not initialized")
	}
	return 1, nil
}

// FieldTestReport is engine_fieldtest_report: refused "off".
func FieldTestReport(trigger string) (string, error) {
	if loadedCore() == nil {
		return "", errors.New("abi: not initialized")
	}
	if trigger != "person" {
		return "", errors.New("abi: unknown trigger")
	}
	return `{"refused":"off"}`, nil
}

// fieldTestWipeLeftovers deletes every ring, outbox entry and the state
// a field-test build left (§1.5): a tester who moves to the release APK
// keeps no rings. Members stay (encrypted, never read).
func fieldTestWipeLeftovers(s *routestore.Store) {
	if s == nil {
		return
	}
	for _, p := range []string{"fieldtest-ring:", "fieldtest-out:", "fieldtest-state"} {
		keys, err := s.ListSecretKeys(p)
		if err != nil {
			continue
		}
		for _, k := range keys {
			if strings.HasPrefix(k, p) {
				_ = s.DeleteSecret(k)
			}
		}
	}
}
