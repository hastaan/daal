//go:build singbox

package engine

import (
	"errors"
	"testing"
	"time"
)

func TestCloseWithin(t *testing.T) {
	want := errors.New("closed")
	if err := closeWithin(time.Minute, func() error { return want }); err != want {
		t.Fatalf("a quick close: %v", err)
	}
	release := make(chan struct{})
	finished := make(chan struct{})
	t0 := time.Now()
	if err := closeWithin(20*time.Millisecond, func() error { <-release; close(finished); return nil }); err != nil {
		t.Fatal(err)
	}
	if time.Since(t0) > 5*time.Second {
		t.Fatal("a stuck close held the caller")
	}
	close(release)
	<-finished // it went on
}
