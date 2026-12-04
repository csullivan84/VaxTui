package server

import (
	"strings"

	"shelley.exe.dev/llm/predictable"
	"sync"
	"testing"
	"time"

	"shelley.exe.dev/db"
)

// fakeWarmTimers holds the refreshes a conversation armed, to fire them
// without waiting.
type fakeWarmTimers struct {
	mu     sync.Mutex
	armed  []*fakeWarmTimer
	delays []time.Duration
}

type fakeWarmTimer struct {
	fire    func()
	stopped bool
}

func (f *fakeWarmTimer) Stop() bool { f.stopped = true; return true }

func (f *fakeWarmTimers) afterFunc(d time.Duration, fire func()) cacheWarmTimer {
	f.mu.Lock()
	defer f.mu.Unlock()
	timer := &fakeWarmTimer{fire: fire}
	f.armed = append(f.armed, timer)
	f.delays = append(f.delays, d)
	return timer
}

func (f *fakeWarmTimers) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.armed)
}

func (f *fakeWarmTimers) last() (*fakeWarmTimer, time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.armed[len(f.armed)-1], f.delays[len(f.delays)-1]
}

// keepWarmConversation starts a conversation with the given keep-warm
// window, runs one turn and returns its manager and fake timers.
func keepWarmConversation(t *testing.T, minutes int) (*Server, *db.DB, *ConversationManager, *fakeWarmTimers, string, *predictable.Service) {
	t.Helper()
	srv, database, service := newTestServer(t)
	t.Cleanup(func() { stopActiveConversationLoops(srv) })
	conv, err := database.CreateConversation(t.Context(), nil, true, nil, nil, db.ConversationOptions{CacheKeepWarmMinutes: minutes})
	if err != nil {
		t.Fatal(err)
	}
	id := conv.ConversationID
	manager, err := srv.getOrCreateConversationManager(t.Context(), id, "")
	if err != nil {
		t.Fatal(err)
	}
	timers := &fakeWarmTimers{}
	manager.mu.Lock()
	manager.cacheWarmAfterFunc = timers.afterFunc
	manager.mu.Unlock()
	sendChat(t, srv, id, "echo: first", false)
	waitFor(t, 5*time.Second, func() bool {
		return countByType(listMessages(t, database, id), db.MessageTypeAgent) == 1 && !manager.IsAgentWorking()
	})
	return srv, database, manager, timers, id, service
}

func cacheWarmMarkers(t *testing.T, database *db.DB, id string) int {
	n := 0
	for _, m := range listMessages(t, database, id) {
		if m.OtherUsageData != nil && strings.Contains(*m.OtherUsageData, `"cache_warm"`) {
			n++
		}
	}
	return n
}

func TestCacheKeepWarmRefreshesBeforeExpiryAndRecordsUsage(t *testing.T) {
	srv, database, manager, timers, id, service := keepWarmConversation(t, 20)
	waitFor(t, 5*time.Second, func() bool { return timers.count() == 1 })
	timer, delay := timers.last()
	// predictable's cache lives 5 minutes; the refresh comes at 4.
	if delay < 3*time.Minute || delay > 4*time.Minute {
		t.Fatalf("first refresh in %v, want about 4m", delay)
	}
	timer.fire()
	if got := len(service.WarmRequests()); got != 1 {
		t.Fatalf("warm requests = %d, want 1", got)
	}
	if got := cacheWarmMarkers(t, database, id); got != 1 {
		t.Fatalf("cache_warm usage markers = %d, want 1", got)
	}
	if timers.count() != 2 {
		t.Fatalf("armed %d refreshes, want the next one armed", timers.count())
	}

	// A new turn cancels the pending refresh; firing it anyway does nothing.
	pending, _ := timers.last()
	sendChat(t, srv, id, "echo: second", false)
	waitFor(t, 5*time.Second, func() bool {
		return countByType(listMessages(t, database, id), db.MessageTypeAgent) == 2 && !manager.IsAgentWorking()
	})
	if !pending.stopped {
		t.Fatal("activity left the earlier refresh armed")
	}
	pending.fire()
	if got := len(service.WarmRequests()); got != 1 {
		t.Fatalf("a cancelled refresh warmed the cache: %d requests", got)
	}
}

func TestCacheKeepWarmOffByDefault(t *testing.T) {
	_, _, manager, timers, _, service := keepWarmConversation(t, 0)
	// The turn's end schedules on the loop's goroutine; scheduling again here
	// makes the check independent of that timing.
	manager.scheduleCacheWarm()
	if timers.count() != 0 || len(service.WarmRequests()) != 0 {
		t.Fatalf("keep-warm 0 armed %d refreshes", timers.count())
	}
}

func TestCacheKeepWarmSkipsAWindowTheCacheOutlives(t *testing.T) {
	_, _, manager, timers, _, _ := keepWarmConversation(t, 4)
	manager.scheduleCacheWarm()
	if timers.count() != 0 {
		t.Fatalf("a 4 minute window armed %d refreshes of a 5 minute cache", timers.count())
	}
}

func TestCacheKeepWarmIsASetting(t *testing.T) {
	e := newProfileEnv(t)
	e.want(400, "POST", "/api/profiles", `{"name":"Negative","cache_keep_warm_minutes":-1}`)
	e.want(201, "POST", "/api/profiles", `{"name":"Warm","cache_keep_warm_minutes":20}`)
	conv, err := e.database.CreateConversation(t.Context(), nil, true, nil, nil, db.ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	e.want(200, "POST", "/api/conversation/"+conv.ConversationID+"/settings", `{"profile":"Warm"}`)
	got, err := e.database.GetConversationByID(t.Context(), conv.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	if opts := db.ParseConversationOptions(got.ConversationOptions); opts.CacheKeepWarmMinutes != 20 {
		t.Fatalf("conversation keep-warm = %d, want the profile's 20", opts.CacheKeepWarmMinutes)
	}
	var marker string
	for _, m := range listMessages(t, e.database, conv.ConversationID) {
		if m.Type == string(db.MessageTypeModelChange) && m.UserData != nil {
			marker = *m.UserData
		}
	}
	if !strings.Contains(marker, `"cache_keep_warm_minutes":20`) || !strings.Contains(marker, "cache kept warm for 20 minutes") {
		t.Fatalf("settings marker = %s", marker)
	}
}

// A keep-warm window longer than Cleanup's idle limit is not cut short by
// evicting the conversation; once the window ends, it is evicted as usual.
func TestCacheKeepWarmOutlastsIdleCleanup(t *testing.T) {
	srv, _, manager, timers, id, service := keepWarmConversation(t, 60)
	waitFor(t, 5*time.Second, func() bool { return timers.count() == 1 })
	idle := func() {
		manager.mu.Lock()
		manager.lastActivity = time.Now().Add(-31 * time.Minute)
		manager.mu.Unlock()
	}
	active := func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		_, ok := srv.activeConversations[id]
		return ok
	}
	idle()
	srv.Cleanup()
	if !active() {
		t.Fatal("Cleanup evicted a conversation inside its keep-warm window")
	}
	timer, _ := timers.last()
	timer.fire()
	if got := len(service.WarmRequests()); got != 1 {
		t.Fatalf("warm requests = %d, want 1", got)
	}

	manager.mu.Lock()
	manager.cacheWarmUntil = time.Now().Add(-time.Second)
	manager.mu.Unlock()
	idle()
	srv.Cleanup()
	if active() {
		t.Fatal("Cleanup kept an idle conversation after its keep-warm window")
	}
}
