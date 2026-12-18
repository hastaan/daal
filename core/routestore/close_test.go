package routestore

import (
	"bytes"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Close (and PanicWipe) while other goroutines are still using the
// store. The engine closes the store at engine_shutdown without waiting
// for every goroutine that may touch it: a relay-recovery walk is given
// recoverShutdownWait to wind down and then the store closes under it
// (core/abi Shutdown). Such a late caller must get an error, never a
// crash (a nil database handle), never a race on the key that Close
// zeroes, and never a wrong secret. Run under -race: before Close was
// made safe this test raced on s.key and s.db, and could panic.
func TestCloseWhileInUseGivesErrorsNotACrash(t *testing.T) {
	for _, how := range []string{"close", "panic_wipe"} {
		t.Run(how, func(t *testing.T) {
			s, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			seedRoutes(t, s, 4)
			want := []byte(`{"type":"vless"}`)

			const workers = 6
			var (
				wg      sync.WaitGroup
				closed  atomic.Bool
				rounds  atomic.Int64
				late    atomic.Int64
				badMu   sync.Mutex
				bad     []string
				stop    = make(chan struct{})
				started = make(chan struct{}, workers)
				now     = time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
				fail    = func(f string, a ...any) {
					badMu.Lock()
					bad = append(bad, fmt.Sprintf(f, a...))
					badMu.Unlock()
				}
			)
			for i := 0; i < workers; i++ {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					id := fmt.Sprintf("r%d", i%4+1)
					first := true
					for {
						select {
						case <-stop:
							return
						default:
						}
						// After Close had returned, every call must fail.
						after := closed.Load()
						got, gerr := s.GetSecret("route:" + id)
						if gerr == nil && !bytes.Equal(got, want) {
							fail("GetSecret(%s) = %q, want %q", id, got, want)
						}
						_, lerr := s.ListRoutes()
						perr := s.PutSecret("scratch:"+id, []byte("x"))
						derr := s.DeleteSecret("scratch:" + id)
						ferr := s.RecordFailure(id, "timeout", now.Add(time.Minute), now)
						if after {
							late.Add(1)
							for what, e := range map[string]error{"GetSecret": gerr, "ListRoutes": lerr,
								"PutSecret": perr, "DeleteSecret": derr, "RecordFailure": ferr} {
								if e == nil {
									fail("%s after Close: no error", what)
								}
							}
						}
						rounds.Add(1)
						if first {
							first = false
							started <- struct{}{}
						}
					}
				}(i)
			}
			for i := 0; i < workers; i++ {
				<-started
			}
			if how == "close" {
				if err := s.Close(); err != nil {
					t.Fatalf("Close: %v", err)
				}
			} else if err := s.PanicWipe(); err != nil {
				t.Fatalf("PanicWipe: %v", err)
			}
			closed.Store(true)
			for late.Load() < workers {
				time.Sleep(time.Millisecond)
			}
			close(stop)
			wg.Wait()
			if len(bad) > 0 {
				t.Fatalf("%d bad results (%d rounds); first: %s", len(bad), rounds.Load(), bad[0])
			}
			// A second Close is harmless.
			if err := s.Close(); err != nil {
				t.Fatalf("second Close: %v", err)
			}
		})
	}
}
