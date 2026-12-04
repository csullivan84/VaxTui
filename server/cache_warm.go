package server

import (
	"context"
	"errors"
	"math"
	"time"

	"shelley.exe.dev/llm"
)

// maxCacheKeepWarmMinutes keeps the minute setting within time.Duration.
const maxCacheKeepWarmMinutes = int(math.MaxInt64 / time.Minute)

// cacheWarmTimer is the part of *time.Timer cache warming uses, so tests can
// fire a refresh without waiting for it.
type cacheWarmTimer interface{ Stop() bool }

func realAfterFunc(d time.Duration, f func()) cacheWarmTimer { return time.AfterFunc(d, f) }

// cancelCacheWarmLocked stops pending cache refreshes. Any activity, a
// settings change, a reset loop and a cancellation go through here.
func (cm *ConversationManager) cancelCacheWarmLocked() {
	cm.cacheWarmVersion++
	cm.cacheWarmUntil = time.Time{}
	if cm.cacheWarmTimer != nil {
		cm.cacheWarmTimer.Stop()
		cm.cacheWarmTimer = nil
	}
}

func (cm *ConversationManager) cancelCacheWarm() {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.cancelCacheWarmLocked()
}

func (cm *ConversationManager) cacheWarmBlockedLocked() bool {
	return cm.agentWorking || cm.distilling || cm.cancelling || cm.loopTearingDown || cm.changingSettings
}

// scheduleCacheWarm arms cache refreshes after a successful turn, for the
// conversation's cache_keep_warm_minutes. Each refresh replays the turn's last
// request, so it costs a cache read of the whole context; a setting of 0, the
// default, never refreshes.
func (cm *ConversationManager) scheduleCacheWarm() {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	if cm.role != roleTopLevel || cm.cacheWarmBlockedLocked() {
		return
	}
	cm.cancelCacheWarmLocked()
	minutes := cm.conversationOptions.CacheKeepWarmMinutes
	if minutes <= 0 {
		return
	}
	now := time.Now()
	cm.scheduleCacheWarmLocked(cm.cacheWarmVersion, now.Add(time.Duration(minutes)*time.Minute), now)
}

// scheduleCacheWarmLocked arms a refresh shortly before the cache last
// refreshed at refreshed expires, if that happens before warmUntil. A provider
// whose cache outlives the window, or that cannot warm it, is never called.
func (cm *ConversationManager) scheduleCacheWarmLocked(version uint64, warmUntil, refreshed time.Time) {
	ttl := llm.CacheTTL(cm.lastRequestService)
	if ttl == 0 || cm.lastRequest == nil || !refreshed.Add(ttl).Before(warmUntil) {
		return
	}
	afterFunc := cm.cacheWarmAfterFunc
	if afterFunc == nil {
		afterFunc = realAfterFunc
	}
	cm.cacheWarmUntil = warmUntil
	cm.cacheWarmTimer = afterFunc(time.Until(refreshed.Add(ttl-ttl/5)), func() {
		if err := cm.warmCache(version, warmUntil); err != nil {
			cm.logger.Error("prompt cache warm failed", "error", err)
		}
	})
}

// warmCache replays the last successful request without generating output,
// records its usage, then arms the next refresh. A failed or unsupported
// refresh ends the sequence.
func (cm *ConversationManager) warmCache(version uint64, warmUntil time.Time) error {
	cm.mu.Lock()
	if cm.cacheWarmVersion != version || cm.cacheWarmBlockedLocked() {
		cm.mu.Unlock()
		return nil
	}
	cm.cacheWarmTimer = nil
	req, service := cm.lastRequest, cm.lastRequestService
	cm.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	refreshed := time.Now()
	usage, err := llm.WarmCache(ctx, service, req)
	if errors.Is(err, llm.ErrCacheWarmUnsupported) {
		cm.logger.Info("prompt cache warming skipped", "reason", err)
		return nil
	}
	if err != nil {
		return err
	}
	marker, err := cm.db.CreateUsageMessage(ctx, cm.conversationID, []llm.PurposedUsage{{Purpose: "cache_warm", Usage: usage}})
	if err != nil {
		return err
	}
	if marker != nil && cm.server != nil {
		cm.server.notifySubscribers(ctx, cm.conversationID, *marker)
	}
	cm.mu.Lock()
	defer cm.mu.Unlock()
	if cm.cacheWarmVersion == version {
		cm.scheduleCacheWarmLocked(version, warmUntil, refreshed)
	}
	return nil
}
