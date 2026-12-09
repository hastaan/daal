package appsscript_test

// How far a failed Put got (lane 2G, G2). A refusal proves the script
// lacks the update only when no earlier route lost its answer; "stale"
// never proves it.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"daal/publisher/deploy/freshness"
	"daal/publisher/deploy/freshness/backends/appsscript"
	"daal/publisher/deploy/freshness/backends/appsscript/appsscripttest"
)

func stageOf(err error) freshness.PutStage {
	var pe *freshness.PutError
	if errors.As(err, &pe) {
		return pe.Stage
	}
	return 0
}

func TestPut_StageOfAFailure(t *testing.T) {
	ctx := context.Background()
	pack := []byte("signed pack")

	// A container that cannot be built: nothing is sent.
	f := appsscripttest.New()
	defer f.Close()
	url := byHand(t, f)
	noPack, err := appsscript.New(appsscript.Config{ExecURL: url, WriteKey: key(), Network: f.Network()})
	if err != nil {
		t.Fatal(err)
	}
	f.ResetObservations()
	if err := noPack.Put(ctx, notesOnlyDoc(7, pack)); stageOf(err) != freshness.PutNotSent || len(f.Calls) != 0 {
		t.Fatalf("bad container: %v (stage %d, calls %v), want NotSent", err, stageOf(err), f.Calls)
	}

	// The script answered "refused" (another write key): Refused.
	other := make([]byte, 32)
	other[0] = 9
	base := strings.SplitN(url, "?", 2)[0]
	foreign, err := appsscript.SlotURL(base, other, slot)
	if err != nil {
		t.Fatal(err)
	}
	be, err := appsscript.New(appsscript.Config{ExecURL: foreign, WriteKey: other, Pack: pack, Network: f.Network()})
	if err != nil {
		t.Fatal(err)
	}
	if err := be.Put(ctx, doc(8, pack)); stageOf(err) != freshness.PutRefused {
		t.Fatalf("refused: %v (stage %d), want Refused", err, stageOf(err))
	}

	// The same refusal after the front lost its answer is not proof.
	f.BlockFront = true
	if err := be.Put(ctx, doc(9, pack)); err == nil || stageOf(err) != 0 {
		t.Fatalf("refused after a lost route: %v (stage %d), want unmarked", err, stageOf(err))
	}
	f.BlockFront = false

	// "stale" is never Refused: the script may hold this very update
	// from a route whose answer was lost.
	own, err := appsscript.New(appsscript.Config{ExecURL: url, WriteKey: key(), Pack: pack, Network: f.Network()})
	if err != nil {
		t.Fatal(err)
	}
	id, _, _, _ := freshness.ValidateAppsScriptURL(url)
	f.SetStored(id, slot, 99, string(appsscript.Empty(slot)))
	if err := own.Put(ctx, doc(10, pack)); err == nil || stageOf(err) != 0 {
		t.Fatalf("stale: %v (stage %d), want unmarked", err, stageOf(err))
	}
	f.BlockFront = true
	if err := own.Put(ctx, doc(11, pack)); err == nil || stageOf(err) != 0 {
		t.Fatalf("front lost, then stale: %v (stage %d), want unmarked", err, stageOf(err))
	}

	// A 503 error page sent after the script stored the update: not
	// proof, so unmarked (sent, no answer heard).
	f.BlockFront = false
	f.PostStatus = 503
	if err := own.Put(ctx, doc(300, pack)); err == nil || stageOf(err) != 0 {
		t.Fatalf("503: %v (stage %d), want unmarked", err, stageOf(err))
	}
	if seq, _, ok := f.Stored(id, slot); !ok || seq != 300 {
		t.Fatalf("the fake should hold update 300 behind the 503, holds %d (%v)", seq, ok)
	}
	f.PostStatus = 0

	// An answer that is not from Daal's script (a sign-in page) is not
	// proof either.
	f.SignInWall = true
	if err := own.Put(ctx, doc(301, pack)); err == nil || stageOf(err) != 0 {
		t.Fatalf("sign-in page: %v (stage %d), want unmarked", err, stageOf(err))
	}
	f.SignInWall = false

	// A 4xx is proof: no web app at that address.
	gone, err := appsscript.New(appsscript.Config{ExecURL: strings.Replace(url, id, id+"x", 1), WriteKey: key(), Pack: pack, Network: f.Network()})
	if err != nil {
		t.Fatal(err)
	}
	if err := gone.Put(ctx, doc(302, pack)); stageOf(err) != freshness.PutRefused {
		t.Fatalf("404: %v (stage %d), want Refused", err, stageOf(err))
	}

	// Every route lost: unmarked.
	f.BlockFront = true
	f.BlockPlain = true
	if err := own.Put(ctx, doc(200, pack)); err == nil || stageOf(err) != 0 {
		t.Fatalf("every route lost: %v (stage %d), want unmarked", err, stageOf(err))
	}
}
