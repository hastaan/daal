package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Which relay programs the box runs, as the rig knows it from what it
// built or pinned (run.sh passes --box-release):
//
//	tree           this tree's daal-relay-mgmt and daal-relay-health
//	               (--mgmt=tree); the daemon states relay_release "tree"
//	staged:<tag>   a release built and signed but not uploaded
//	               (--mgmt=staged:<dir>)
//	pinned:<tag>   the release the tree's helper pins (no --mgmt)
//	previous:<tag> an older release, still in the field until its
//	               publisher rebuilds (--mgmt=previous:<dir>)
//
// Whether the wave 3 relay behaviour is judged follows from this, never
// from what the relay says about itself: a daemon that stops stating its
// release must turn the world red, not turn its checks into "recorded".
const firstWave3Release = "relay-v1.7.0"

var relayTagRe = regexp.MustCompile(`^relay-v(\d+)\.(\d+)\.(\d+)$`)

// BoxRelease is the parsed --box-release.
type BoxRelease struct {
	Kind string // tree, staged, pinned, previous
	Tag  string // empty for tree
}

func parseBoxRelease(s string) (BoxRelease, error) {
	kind, tag, _ := strings.Cut(s, ":")
	switch kind {
	case "tree":
		if tag != "" {
			return BoxRelease{}, fmt.Errorf("--box-release=tree takes no tag")
		}
	case "staged", "pinned", "previous":
		if tag == "" {
			return BoxRelease{}, fmt.Errorf("--box-release=%s needs :<tag>", kind)
		}
	default:
		return BoxRelease{}, fmt.Errorf("--box-release %q: want tree, staged:<tag>, pinned:<tag> or previous:<tag>", s)
	}
	return BoxRelease{Kind: kind, Tag: tag}, nil
}

// releaseAtLeast compares two relay tags; a tag that is not
// relay-vX.Y.Z is never at least anything.
func releaseAtLeast(tag, min string) bool {
	a, b := relayTagRe.FindStringSubmatch(tag), relayTagRe.FindStringSubmatch(min)
	if a == nil || b == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return true
}

// ExpectRelease is what the relay's /identity must state as
// relay_release: "tree" for a tree build, the tag for a staged release
// (always new) and for a pinned or previous release from relay-v1.7.0
// on, and nothing for an older release (relay-v1.6.0 cannot say).
func (b BoxRelease) ExpectRelease() string {
	switch b.Kind {
	case "tree":
		return "tree"
	case "staged":
		return b.Tag
	case "pinned", "previous":
		if releaseAtLeast(b.Tag, firstWave3Release) {
			return b.Tag
		}
	}
	return ""
}

// New says the box runs relay-v1.7.0 behaviour (renewal, quiet logs,
// used tokens on disk, ws ALPN): every such check is judged.
func (b BoxRelease) New() bool { return b.ExpectRelease() != "" }

// String names the box for a note.
func (b BoxRelease) String() string {
	if b.Tag == "" {
		return b.Kind
	}
	return b.Kind + " " + b.Tag
}

// notJudged is the note of a check that is recorded only: the box runs
// a release older than the first one with the behaviour.
func (b BoxRelease) notJudged() string {
	return fmt.Sprintf("recorded, not judged: the box runs %s, older than %s", b, firstWave3Release)
}
