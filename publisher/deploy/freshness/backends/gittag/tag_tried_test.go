package gittag

// TagTried and the read-back after a lost tag answer (lane 2G, G1).
// Phones find a note by its tag only, so "was the tag request made" is
// the fact the app needs to decide whether the update may be out. False
// must be a proven fact; a lost answer is read back once.

import (
	"context"
	"testing"

	"daal/bundle-go/bundle"
	"daal/publisher/deploy/freshness/backends/gittag/gittagtest"
)

func TestPublish_TagTriedFalseBeforeTheTagRequest(t *testing.T) {
	base := "/repos/" + owner + "/" + repo
	for _, match := range []string{
		"GET " + base, // the repository read (the first call)
		"GET " + base + "/git/matching-refs/tags", // the tag list
		"POST " + base + "/git/commits",           // the commit
	} {
		f := newFake(t)
		c := client(t, f, testToken)
		k := standbyKey(t)
		f.Fail(gittagtest.Fault{Match: match, Status: 500, Times: 1})
		res, err := c.Publish(context.Background(), publishIn(t, 1, &k, container(t, &k), bundle.StandbyCommit(k)))
		if err == nil {
			t.Fatalf("%s: the fault did not fail the publish", match)
		}
		if res.TagTried {
			t.Fatalf("%s: tag_tried is true although the tag request was never made", match)
		}
		if len(f.TagNames(owner, repo)) != 0 {
			t.Fatalf("%s: a tag was written", match)
		}
	}
}

func TestPublish_TagTriedOnAFailedTagRequest(t *testing.T) {
	f := newFake(t)
	c := client(t, f, testToken)
	k := standbyKey(t)
	f.Fail(gittagtest.Fault{Match: "POST /repos/" + owner + "/" + repo + "/git/refs", Status: 500, Times: 1})
	res, err := c.Publish(context.Background(), publishIn(t, 1, &k, container(t, &k), bundle.StandbyCommit(k)))
	if !IsKind(err, KindGitHub) || !res.TagTried || res.Changed {
		t.Fatalf("res %+v err %v, want github with tag_tried", res, err)
	}
	// The read-back ran and found nothing.
	if !hasCall(f, "GET /repos/"+owner+"/"+repo+"/git/ref/tags/") {
		t.Fatalf("no read-back after a 5xx: %v", f.Calls)
	}
}

// GitHub applied the tag and the answer was lost: the read-back finds
// it on our commit, so the publish is a plain success.
func TestPublish_LostTagAnswerReadBackSucceeds(t *testing.T) {
	f := newFake(t)
	c := client(t, f, testToken)
	k := standbyKey(t)
	f.Fail(gittagtest.Fault{Match: "POST /repos/" + owner + "/" + repo + "/git/refs", DropAnswer: true, Times: 1})
	res, err := c.Publish(context.Background(), publishIn(t, 1, &k, container(t, &k), bundle.StandbyCommit(k)))
	if err != nil || !res.Changed || !res.TagTried || res.Seq != 1 {
		t.Fatalf("res %+v err %v, want a success found by the read-back", res, err)
	}
	if tags := f.TagNames(owner, repo); len(tags) != 1 {
		t.Fatalf("tags %v", tags)
	}
}

// The answer was lost and the read-back fails too: the failure stands,
// and the tag is reported as tried (it may exist).
func TestPublish_LostTagAnswerUnreadable(t *testing.T) {
	f := newFake(t)
	c := client(t, f, testToken)
	k := standbyKey(t)
	f.Fail(gittagtest.Fault{Match: "POST /repos/" + owner + "/" + repo + "/git/refs", DropAnswer: true, Times: 1})
	f.Fail(gittagtest.Fault{Match: "GET /repos/" + owner + "/" + repo + "/git/ref/tags/", Status: 500})
	res, err := c.Publish(context.Background(), publishIn(t, 1, &k, container(t, &k), bundle.StandbyCommit(k)))
	if !IsKind(err, KindNetwork) || !res.TagTried || res.Changed {
		t.Fatalf("res %+v err %v, want network with tag_tried", res, err)
	}
}

// A run that changes nothing never tried a tag.
func TestPublish_TagTriedFalseWhenNothingChanged(t *testing.T) {
	f := newFake(t)
	c := client(t, f, testToken)
	k := standbyKey(t)
	in := publishIn(t, 1, &k, nil, bundle.StandbyCommit(k))
	if _, err := c.Publish(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	res, err := c.Publish(context.Background(), in)
	if err != nil || res.Reason != ReasonAlreadyPublished || res.TagTried {
		t.Fatalf("res %+v err %v", res, err)
	}
}

func hasCall(f *gittagtest.Fake, prefix string) bool {
	for _, c := range f.Calls {
		if len(c) >= len(prefix) && c[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}
