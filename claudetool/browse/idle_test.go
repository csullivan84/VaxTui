package browse

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// TestStaleIdleTimerDoesNotKillActiveBrowser verifies that an idleShutdown
// callback already waiting on b.mux when resetIdleTimerLocked advances the
// generation does not tear down the active browser.
func TestStaleIdleTimerDoesNotKillActiveBrowser(t *testing.T) {
	ctx := t.Context()
	bt := NewBrowseTools(ctx, time.Minute)
	defer bt.Close()

	browserCtx, browserCancel := context.WithCancel(ctx)
	bt.mux.Lock()
	bt.browserCtx = browserCtx
	bt.browserCtxCancel = browserCancel
	bt.resetIdleTimerLocked()
	staleGen := bt.idleGen

	// Simulate the gen-1 timer callback having fired and now blocking on
	// bt.mux.Lock() while GetBrowserContext resets the idle timer.
	staleDone := make(chan struct{})
	go func() {
		defer close(staleDone)
		bt.idleShutdown(staleGen)
	}()

	bt.resetIdleTimerLocked()
	currentGen := bt.idleGen
	bt.mux.Unlock()

	<-staleDone

	bt.mux.Lock()
	stillActive := bt.browserCtx == browserCtx && browserCtx.Err() == nil
	bt.mux.Unlock()
	if !stillActive {
		t.Fatal("stale idleShutdown killed active browser")
	}

	// The current generation still shuts down the idle browser.
	bt.idleShutdown(currentGen)
	if browserCtx.Err() == nil {
		t.Fatal("current-generation idleShutdown did not cancel browser context")
	}
	bt.mux.Lock()
	cleared := bt.browserCtx == nil
	bt.mux.Unlock()
	if !cleared {
		t.Fatal("current-generation idleShutdown did not clear browserCtx")
	}
}

// TestIdleTimerResetDelaysShutdown verifies with virtual time that resetting
// the idle timer postpones shutdown to a full idleTimeout after the reset.
func TestIdleTimerResetDelaysShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		bt := NewBrowseTools(ctx, time.Minute)
		defer bt.Close()

		browserCtx, browserCancel := context.WithCancel(ctx)
		bt.mux.Lock()
		bt.browserCtx = browserCtx
		bt.browserCtxCancel = browserCancel
		bt.resetIdleTimerLocked()
		bt.mux.Unlock()

		start := time.Now()
		<-time.After(40 * time.Second)
		if browserCtx.Err() != nil {
			t.Fatal("browser shut down before idleTimeout")
		}

		// Touch the browser, extending the idle deadline to 40s + 1m.
		if _, err := bt.GetBrowserContext(); err != nil {
			t.Fatalf("GetBrowserContext: %v", err)
		}

		<-time.After(40 * time.Second)
		if browserCtx.Err() != nil {
			t.Fatal("browser shut down at original idle deadline after reset")
		}

		<-browserCtx.Done()
		if got, want := time.Since(start), 40*time.Second+time.Minute; got != want {
			t.Errorf("browser shut down at %s, want %s", got, want)
		}
	})
}
