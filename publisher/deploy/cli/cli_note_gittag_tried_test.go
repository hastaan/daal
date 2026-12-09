package cli

// tag_tried on the failure line of `note-gittag publish` (lane 2G, G1).
// The wizard keeps the old address after an address move when the note
// may have been written; false must only ever mean "the tag request was
// never made".

import (
	"testing"

	"daal/publisher/deploy/freshness/backends/gittag/gittagtest"
)

func ngtPublishCreds() map[string]any {
	secret, _ := ngtSecret()
	return map[string]any{"token": ngtToken, "owner": ngtOwner, "repo": ngtRepo,
		"update_secret": secret, "update_audience": "people", "seq": 1}
}

func TestNoteGitTag_FailureSaysWhetherTheTagWasTried(t *testing.T) {
	base := "POST /repos/" + ngtOwner + "/" + ngtRepo
	cases := []struct {
		name   string
		faults []gittagtest.Fault
		code   string
		tried  bool
	}{
		{"commit refused before the tag", []gittagtest.Fault{{Match: base + "/git/commits", Status: 502}}, "github", false},
		{"tag request answered 500", []gittagtest.Fault{{Match: base + "/git/refs", Status: 500}}, "github", true},
		{"tag answer lost, read-back fails", []gittagtest.Fault{
			{Match: base + "/git/refs", DropAnswer: true},
			{Match: "GET /repos/" + ngtOwner + "/" + ngtRepo + "/git/ref/tags/", Status: 500},
		}, "network", true},
	}
	for _, tc := range cases {
		f := ngtFake(t)
		for _, fl := range tc.faults {
			f.Fail(fl)
		}
		rc, m, all := ngtRun(t, "publish", ngtPublishCreds())
		if rc != 1 || m["ok"] != false || m["code"] != tc.code {
			t.Fatalf("%s: rc %d %v\n%s", tc.name, rc, m, all)
		}
		got, present := m["tag_tried"]
		if !present || got != tc.tried {
			t.Fatalf("%s: tag_tried = %v (present %v), want %v", tc.name, got, present, tc.tried)
		}
	}
}

func TestNoteGitTag_SeqBehindSaysTagNotTried(t *testing.T) {
	ngtFake(t)
	creds := ngtPublishCreds()
	if rc, m, all := ngtRun(t, "publish", creds); rc != 0 || m["tag_tried"] != true {
		t.Fatalf("first publish: rc %d %v\n%s", rc, m, all)
	}
	creds["now"] = "2026-12-01T00:00:00Z"
	rc, m, _ := ngtRun(t, "publish", creds)
	if rc != exitNoteGitTagSeq || m["code"] != "seq_behind" || m["tag_tried"] != false {
		t.Fatalf("rc %d %v", rc, m)
	}
}

// The lost answer that GitHub did apply is found by the read-back: a
// success, not a failure the app has to guess about.
func TestNoteGitTag_LostTagAnswerIsASuccess(t *testing.T) {
	f := ngtFake(t)
	f.Fail(gittagtest.Fault{Match: "POST /repos/" + ngtOwner + "/" + ngtRepo + "/git/refs", DropAnswer: true, Times: 1})
	rc, m, all := ngtRun(t, "publish", ngtPublishCreds())
	if rc != 0 || m["ok"] != true || m["changed"] != true || m["tag_tried"] != true {
		t.Fatalf("rc %d %v\n%s", rc, m, all)
	}
}

// check and bad_input carry no tag_tried: neither is a publish that
// reached GitHub's write calls.
func TestNoteGitTag_NoTagTriedOnCheckOrBadInput(t *testing.T) {
	f := ngtFake(t)
	f.Fail(gittagtest.Fault{Match: "GET /user", Status: 500})
	rc, m, _ := ngtRun(t, "check", map[string]any{"token": ngtToken})
	if rc != 1 || m["ok"] != false {
		t.Fatalf("check: rc %d %v", rc, m)
	}
	if _, ok := m["tag_tried"]; ok {
		t.Fatalf("check failure carries tag_tried: %v", m)
	}
	c := ngtPublishCreds()
	c["update_audience"] = "friends"
	rc, m, _ = ngtRun(t, "publish", c)
	if rc != 2 || m["code"] != "bad_input" {
		t.Fatalf("bad input: rc %d %v", rc, m)
	}
	if _, ok := m["tag_tried"]; ok {
		t.Fatalf("bad_input carries tag_tried: %v", m)
	}
}
