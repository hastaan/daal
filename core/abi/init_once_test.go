package abi

import (
	"errors"
	"sync"
	"testing"

	"daal/core/engine"
)

// initOnceForTest starts a Core through InitOnce and stops it at the end.
func initOnceForTest(t *testing.T, dir string) {
	t.Helper()
	already, err := InitOnce(dir, "warn")
	if err != nil {
		t.Fatal(err)
	}
	if already {
		t.Fatal("a fresh process reported an engine already running")
	}
	t.Cleanup(func() { _ = Shutdown() })
}

func TestInitOnce_SameDirKeepsCore(t *testing.T) {
	dir := t.TempDir()
	initOnceForTest(t, dir)
	c1 := loadedCore()
	already, err := InitOnce(dir+"/", "info")
	if err != nil {
		t.Fatal(err)
	}
	if !already {
		t.Fatal("second InitOnce on the same dir did not report already=true")
	}
	if loadedCore() != c1 {
		t.Fatal("second InitOnce replaced the running Core")
	}
}

func TestInitOnce_OtherDirRefused(t *testing.T) {
	initOnceForTest(t, t.TempDir())
	c1 := loadedCore()
	already, err := InitOnce(t.TempDir(), "warn")
	if !errors.Is(err, ErrInitOtherDir) {
		t.Fatalf("err = %v, want ErrInitOtherDir", err)
	}
	if already {
		t.Fatal("a refused call reported already=true")
	}
	if loadedCore() != c1 {
		t.Fatal("a refused InitOnce changed the Core")
	}
}

func TestInitOnce_AfterShutdownStartsFresh(t *testing.T) {
	dir := t.TempDir()
	initOnceForTest(t, dir)
	c1 := loadedCore()
	if err := Shutdown(); err != nil {
		t.Fatal(err)
	}
	already, err := InitOnce(dir, "warn")
	if err != nil {
		t.Fatal(err)
	}
	if already {
		t.Fatal("InitOnce after Shutdown reported already=true")
	}
	if c := loadedCore(); c == nil || c == c1 {
		t.Fatal("InitOnce after Shutdown did not build a fresh Core")
	}
}

func TestInitOnce_ConcurrentCallsOneCore(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(func() { _ = Shutdown() })
	const n = 16
	var (
		wg      sync.WaitGroup
		start   = make(chan struct{})
		mu      sync.Mutex
		fresh   int
		cores   = map[*Core]bool{}
		failure error
	)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			already, err := InitOnce(dir, "warn")
			c := loadedCore()
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failure = err
				return
			}
			if !already {
				fresh++
			}
			cores[c] = true
		}()
	}
	close(start)
	wg.Wait()
	if failure != nil {
		t.Fatal(failure)
	}
	if fresh != 1 {
		t.Fatalf("%d callers built a Core, want exactly 1", fresh)
	}
	if len(cores) != 1 {
		t.Fatalf("callers saw %d different Cores, want 1", len(cores))
	}
}

// The reason InitOnce exists: a recreated activity's second engine_init
// must not drop the route that carries the tunnel.
func TestInitOnce_KeepsActiveRoute(t *testing.T) {
	dir := t.TempDir()
	initOnceForTest(t, dir)
	c := mustCore()
	seedStableRoute(t, c, "r-st")
	stub, ok := c.driver.(*engine.Stub)
	if !ok {
		t.Skipf("driver is %T, not the stub", c.driver)
	}
	if err := SetRoute("r-st"); err != nil {
		t.Fatal(err)
	}
	if id, _ := c.activeRouteFromMemory(); id != "r-st" {
		t.Fatalf("active route = %q before the second init, want r-st", id)
	}
	if _, err := InitOnce(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	if loadedCore() != c {
		t.Fatal("the second engine_init replaced the Core carrying the tunnel")
	}
	if id, _ := c.activeRouteFromMemory(); id != "r-st" {
		t.Fatalf("active route = %q after the second init, want r-st", id)
	}
	if !stub.Connected() {
		t.Fatal("the second engine_init stopped the running instance")
	}
}
