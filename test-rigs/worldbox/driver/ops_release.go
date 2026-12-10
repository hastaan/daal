package main

import (
	"fmt"
	"os"
	"time"
)

func init() { Ops["release"] = opRelease }

// opRelease: the relay says which release it runs (M-NO-UPGRADE, design
// note 3.14 and 7.5). New behaviour in the helper and the app is keyed on
// /identity's relay_release, never on a guess, so every box must state
// exactly what the rig built it from (box_release.go): "tree" for a tree
// build, the tag for a staged release or a pinned or previous release
// from relay-v1.7.0 on, and nothing for an older release, which cannot
// say. run.sh --mgmt=staged:<dir> also sets WB_EXPECT_RELEASE to the
// staged tag, which wins.
func opRelease(rc *RunCtx) {
	const phase = "op:release"
	t0 := time.Now()
	want := os.Getenv("WB_EXPECT_RELEASE")
	if want == "" {
		want = rc.box.ExpectRelease()
	}
	have := rc.identity.RelayRelease
	ev := map[string]any{"relay_release": have, "expected": want, "box": rc.box.String()}
	rc.R.Add("", phase, "relay_release", Pass, got(have == want, Pass, Fail),
		got(have == want, "", fmt.Sprintf("the relay states %q; the box runs %s, which states %q", have, rc.box, want)), ev, t0)
}
