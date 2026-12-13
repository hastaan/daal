package cli

// The tester member of a person's file (specs/field-test-v1.md §1.2,
// §7.7): the field-test report address, the report inbox URL, the
// tester's slot and its upload token. The app hands it to
// users-pack-sbpx in the creds JSON it already writes (0600 staging
// file, deleted after the call), as one more member:
//
//	"field_test": {"v":1,"until":"YYYY-MM-DD","report_to":"daal1…","drop":"https://script.google.com/macros/s/<id>/exec","slot":"…","tok":"…"}
//
// exactly the archive member's shape (bundle.ParseFieldTestMemberJSON,
// strict). Absent or null: no member, and the file is written exactly
// as before. Never a flag, never printed (the token is the tester's
// secret): stdout says only "field_test": true|false.
//
// Rules this binary enforces:
//   - only with a person's update secret in the same creds (as the
//     carriers): only a person's file, sealed to them, carries one;
//   - until at most 60 days after the day the file is made;
//   - never in the Everyone file (users-pack-sbp): it is public;
//   - users-pack-sbpx without --creds-file refuses an input that already
//     carries the member;
//   - every rewrite drops a member already in the input
//     (relaypack.RewriteProfilesForRecipientWithFieldTest).

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"daal/bundle-go/bundle"
)

var (
	errEveryoneFileFieldTest = errors.New(
		"the Everyone file may not carry a tester member (field_test)")
	errFieldTestNeedsSecret = errors.New(
		"field_test needs a person's update_secret in the same creds")
	errInputCarriesFieldTest = errors.New(
		"the input already carries a tester member; give --creds-file so the file is rewritten for this person")
	errFieldTestTooLong = errors.New(
		"field_test's until is more than 60 days after today")
)

// fieldTestMemberFromCredsFile reads the member; nil when absent or
// null. now is the day the file is made (until ≤ now + 60 days).
func fieldTestMemberFromCredsFile(path string, now time.Time) (*bundle.FieldTestMember, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c struct {
		FieldTest json.RawMessage `json:"field_test"`
	}
	if err := json.Unmarshal(body, &c); err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	if len(c.FieldTest) == 0 || string(c.FieldTest) == "null" {
		return nil, nil
	}
	m, err := bundle.ParseFieldTestMemberJSON(c.FieldTest)
	if err != nil {
		// The value is not echoed.
		return nil, errors.New("field_test is malformed (see specs/field-test-v1.md §1.2)")
	}
	until, err := time.Parse("2006-01-02", m.Until)
	if err != nil {
		return nil, errors.New("field_test is malformed (see specs/field-test-v1.md §1.2)")
	}
	y, mo, d := now.UTC().Date()
	if until.After(time.Date(y, mo, d, 0, 0, 0, 0, time.UTC).AddDate(0, 0, bundle.FieldTestMaxDays)) {
		return nil, errFieldTestTooLong
	}
	return m, nil
}

// credsCarryFieldTest reports whether the creds JSON has a non-null
// field_test member (for the Everyone file's refusal, which must not
// depend on the member being well formed).
func credsCarryFieldTest(path string) (bool, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	var c struct {
		FieldTest json.RawMessage `json:"field_test"`
	}
	if err := json.Unmarshal(body, &c); err != nil {
		return false, fmt.Errorf("parse: %w", err)
	}
	return len(c.FieldTest) > 0 && string(c.FieldTest) != "null", nil
}

// packNow is the clock users-pack-sbpx judges a member's until by;
// tests pin it.
var packNow = time.Now
