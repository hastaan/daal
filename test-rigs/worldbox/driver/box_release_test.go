package main

import "testing"

// The judged/recorded split follows the box the rig built, not the
// relay's own claim (review finding R4). A tree or staged box is always
// judged; a pinned or previous box only from relay-v1.7.0 on.
func TestBoxReleaseJudgedFromWhatTheRigBuilt(t *testing.T) {
	cases := []struct {
		arg, expect string
	}{
		{"tree", "tree"},
		{"staged:relay-v1.7.0", "relay-v1.7.0"},
		{"staged:relay-v1.7.0-rc1", "relay-v1.7.0-rc1"}, // staged is always new
		{"pinned:relay-v1.6.0", ""},
		{"pinned:relay-v1.7.0", "relay-v1.7.0"},
		{"pinned:relay-v1.10.0", "relay-v1.10.0"},
		{"pinned:relay-v2.0.0", "relay-v2.0.0"},
		{"previous:relay-v1.6.0", ""},
		{"previous:relay-v1.5.1", ""},
		{"previous:relay-v1.7.0", "relay-v1.7.0"},
		{"pinned:not-a-tag", ""},
	}
	for _, c := range cases {
		b, err := parseBoxRelease(c.arg)
		if err != nil {
			t.Fatalf("%s: %v", c.arg, err)
		}
		if got := b.ExpectRelease(); got != c.expect {
			t.Errorf("%s: ExpectRelease %q, want %q", c.arg, got, c.expect)
		}
		if b.New() != (c.expect != "") {
			t.Errorf("%s: New() = %v", c.arg, b.New())
		}
	}
	for _, bad := range []string{"", "tree:x", "pinned", "pinned:", "staged", "other:relay-v1.7.0"} {
		if _, err := parseBoxRelease(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}
