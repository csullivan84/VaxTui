package server

import (
	"context"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"shelley.exe.dev/db/generated"
)

// A herd member needs attention when its terminal exits, when its linked
// conversation starts waiting on the user, or when its terminal seems to be
// waiting for input. The last is a heuristic, decided only here: the log has
// not grown for herdWaitingQuiet after output, and its last line looks like a
// prompt. The watcher runs only while some herd member's terminal is open; it
// makes no model call and wakes no conversation. Marks live in memory and
// clear when the member is opened, focused, or its condition ends.
const (
	herdWaitingQuiet  = 15 * time.Second
	herdWatchInterval = 3 * time.Second
)

// HerdAttentionItem is one member that needs attention.
type HerdAttentionItem struct {
	HerdID   string `json:"herd_id"`
	HerdName string `json:"herd_name"`
	MemberID string `json:"member_id"`
	Label    string `json:"label"`
	Kind     string `json:"kind"` // exited | waiting | needs_user
	ExitCode *int   `json:"exit_code,omitempty"`
	// ConversationID is the member's linked conversation, if any, so a
	// client can skip speaking a needs_user mark for the conversation it shows.
	ConversationID string `json:"conversation_id,omitempty"`
}

// HerdAttention is the current set of marks. Transition is set only on the
// live frame for a new mark, never on a stream's connect snapshot, so clients
// speak transitions and nothing else.
type HerdAttention struct {
	Items      []HerdAttentionItem `json:"items"`
	Transition *HerdAttentionItem  `json:"transition,omitempty"`
}

// A prompt asks something: a question, a yes/no choice, a password, "press
// enter", or a line ending in ":" or ">". An idle shell prompt ($, #, %) is a
// herd terminal's normal state, not a question.
var herdPromptLine = regexp.MustCompile(`(?i)(\?|\[y/n\]|\(y/n\)|\(yes/no\)|password|passphrase|press (enter|return|any key)|:|>)\s*$|press (enter|return|any key)`)

func looksLikePrompt(line string) bool {
	return herdPromptLine.MatchString(strings.TrimSpace(line))
}

type herdMemberWatch struct {
	terminalID string
	alive      bool
	logSize    int64
	grewAt     time.Time
	waiting    bool
	needsUser  bool
	// needsUserUnknown is set on an entry made by opened for a member not
	// seen before: the next pass takes the conversation state as a baseline.
	needsUserUnknown bool
	// openedGen is the watcher's open count when opened made this entry.
	openedGen uint64
	mark      *HerdAttentionItem
}

type herdWatcher struct {
	server  *Server
	quiet   time.Duration
	mu      sync.Mutex
	members map[string]*herdMemberWatch
	// running is true while the loop goroutine lives; poked asks a loop that
	// found nothing open to look once more before it stops.
	running bool
	poked   bool
	// opens counts calls to opened. A pass keeps an entry opened after it
	// began reading, since its observation predates the new terminal.
	opens uint64
}

func newHerdWatcher(s *Server) *herdWatcher {
	return &herdWatcher{server: s, quiet: herdWaitingQuiet, members: make(map[string]*herdMemberWatch)}
}

// herdObservation is one member as seen by a pass, read without w.mu held.
type herdObservation struct {
	item      HerdAttentionItem
	terminal  string
	alive     bool
	logSize   int64
	lastLine  string
	exitCode  *int
	needsUser bool
}

func (w *herdWatcher) observe(ctx context.Context) ([]herdObservation, error) {
	s := w.server
	var herds []generated.Herd
	members := map[string][]generated.HerdMember{}
	err := s.db.Queries(ctx, func(q *generated.Queries) error {
		var err error
		if herds, err = q.ListActiveHerds(ctx); err != nil {
			return err
		}
		for _, h := range herds {
			if members[h.ID], err = q.ListHerdMembers(ctx, h.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var out []herdObservation
	for _, h := range herds {
		for _, m := range members[h.ID] {
			o := herdObservation{item: HerdAttentionItem{HerdID: h.ID, HerdName: h.Name, MemberID: m.ID, Label: m.Label}}
			if m.TerminalID != nil && *m.TerminalID != "" {
				o.terminal = *m.TerminalID
				if sess := s.terminals.Get(o.terminal); sess != nil && s.terminals.Alive(o.terminal) {
					o.alive = true
					if info, err := os.Stat(sess.LogFile); err == nil {
						o.logSize = info.Size()
						o.lastLine = recentTerminalOutput(sess.LogFile)
					}
				} else if code, err := s.terminals.ExitStatus(o.terminal); err == nil {
					o.exitCode = &code
				}
			}
			if m.ConversationID != nil && *m.ConversationID != "" {
				o.item.ConversationID = *m.ConversationID
				_, state := s.conversationAttention(ctx, *m.ConversationID)
				o.needsUser = state == "needs_user"
			}
			out = append(out, o)
		}
	}
	return out, nil
}

// check runs one pass at now. It reports whether any member's terminal is
// open and returns the new marks, which it has broadcast.
func (w *herdWatcher) check(ctx context.Context, now time.Time) (bool, []HerdAttentionItem, error) {
	w.mu.Lock()
	start := w.opens
	w.mu.Unlock()
	observations, err := w.observe(ctx)
	if err != nil {
		return false, nil, err
	}
	open, transitions := w.apply(now, start, observations)
	return open, transitions, nil
}

// apply records a pass's observations, read after the watcher's open count
// was start, and broadcasts what changed.
func (w *herdWatcher) apply(now time.Time, start uint64, observations []herdObservation) (bool, []HerdAttentionItem) {
	w.mu.Lock()
	defer w.mu.Unlock()
	open := false
	changed := false
	var transitions []HerdAttentionItem
	seen := make(map[string]bool, len(observations))
	for _, o := range observations {
		id := o.item.MemberID
		seen[id] = true
		prev := w.members[id]
		if prev != nil && prev.openedGen > start {
			open = open || prev.alive
			continue // opened while this pass was reading; the next pass sees it
		}
		open = open || o.alive
		cur := &herdMemberWatch{terminalID: o.terminal, alive: o.alive, logSize: o.logSize, needsUser: o.needsUser, grewAt: now}
		w.members[id] = cur
		if prev == nil {
			continue // first sight is a baseline, never an event
		}
		if prev.needsUserUnknown {
			prev.needsUser = o.needsUser
		}
		cur.mark = prev.mark
		if o.alive && o.terminal == prev.terminalID && o.logSize == prev.logSize {
			cur.grewAt = prev.grewAt
		}
		cur.waiting = o.alive && o.logSize > 0 && now.Sub(cur.grewAt) >= w.quiet && looksLikePrompt(o.lastLine)

		var next *HerdAttentionItem
		switch {
		case prev.alive && !o.alive && o.terminal == prev.terminalID && o.exitCode != nil:
			next = &o.item
			next.Kind = "exited"
			next.ExitCode = o.exitCode
		case cur.waiting && !prev.waiting && cur.mark == nil:
			next = &o.item
			next.Kind = "waiting"
		case cur.needsUser && !prev.needsUser && cur.mark == nil:
			next = &o.item
			next.Kind = "needs_user"
		}
		if next != nil {
			cur.mark = next
			transitions = append(transitions, *next)
			changed = true
			continue
		}
		if cur.mark != nil && markEnded(cur.mark.Kind, cur) {
			cur.mark = nil
			changed = true
		}
	}
	for id, m := range w.members {
		if !seen[id] {
			delete(w.members, id)
			changed = changed || m.mark != nil
		}
	}
	if len(transitions) == 0 && changed {
		w.broadcastLocked(nil)
	}
	for i := range transitions {
		w.broadcastLocked(&transitions[i])
	}
	return open, transitions
}

// markEnded reports whether the condition behind a mark is over.
func markEnded(kind string, m *herdMemberWatch) bool {
	switch kind {
	case "exited":
		return m.alive
	case "waiting":
		return !m.waiting
	default:
		return !m.needsUser
	}
}

func (w *herdWatcher) itemsLocked() []HerdAttentionItem {
	items := []HerdAttentionItem{}
	for _, m := range w.members {
		if m.mark != nil {
			items = append(items, *m.mark)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].HerdName != items[j].HerdName {
			return items[i].HerdName < items[j].HerdName
		}
		return items[i].Label < items[j].Label
	})
	return items
}

func (w *herdWatcher) broadcastLocked(transition *HerdAttentionItem) {
	w.server.streamPub.Broadcast(StreamResponse{HerdAttention: &HerdAttention{Items: w.itemsLocked(), Transition: transition}})
}

// snapshot is the current set, without a transition.
func (w *herdWatcher) snapshot() HerdAttention {
	w.mu.Lock()
	defer w.mu.Unlock()
	return HerdAttention{Items: w.itemsLocked()}
}

// mark returns a member's current mark, or nil.
func (w *herdWatcher) mark(memberID string) *HerdAttentionItem {
	w.mu.Lock()
	defer w.mu.Unlock()
	if m := w.members[memberID]; m != nil && m.mark != nil {
		item := *m.mark
		return &item
	}
	return nil
}

// acknowledge clears a member's mark: the user opened or focused it.
func (w *herdWatcher) acknowledge(memberID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if m := w.members[memberID]; m != nil && m.mark != nil {
		m.mark = nil
		w.broadcastLocked(nil)
	}
}

// opened records a member's new terminal as alive and starts the loop, so a
// command that exits before the next pass still counts as an exit. The linked
// conversation's state carries over, so opening a member whose conversation
// already waits on the user is not a new needs_user event.
func (w *herdWatcher) opened(memberID, terminalID string) {
	w.mu.Lock()
	w.opens++
	next := &herdMemberWatch{terminalID: terminalID, alive: true, grewAt: time.Now(), openedGen: w.opens}
	if prev := w.members[memberID]; prev != nil {
		next.needsUser = prev.needsUser
		next.needsUserUnknown = prev.needsUserUnknown
		next.mark = prev.mark
	} else {
		next.needsUserUnknown = true
	}
	w.members[memberID] = next
	w.mu.Unlock()
	w.ensureRunning()
}

// ensureRunning starts the loop if it is not running.
func (w *herdWatcher) ensureRunning() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.poked = true
	if w.running {
		return
	}
	w.running = true
	go w.loop()
}

func (w *herdWatcher) loop() {
	ticker := time.NewTicker(herdWatchInterval)
	defer ticker.Stop()
	for {
		w.mu.Lock()
		w.poked = false
		w.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), herdWatchInterval*10)
		open, _, err := w.check(ctx, time.Now())
		cancel()
		if err != nil {
			// Stop; the next member opened starts the loop again.
			w.server.logger.Error("Herd attention check failed", "error", err)
		}
		if err != nil || !open {
			w.mu.Lock()
			if !w.poked {
				w.running = false
				w.mu.Unlock()
				return
			}
			w.mu.Unlock()
		}
		select {
		case <-w.server.shutdownCh:
			w.mu.Lock()
			w.running = false
			w.mu.Unlock()
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) handleMemberAcknowledge(w http.ResponseWriter, r *http.Request) {
	herdID := r.PathValue("herd_id")
	memberID := r.PathValue("member_id")
	if _, err := s.loadMember(r.Context(), herdID, memberID); err != nil {
		writeAPIError(w, http.StatusNotFound, "not_found", "member not found", map[string]any{"member_id": memberID})
		return
	}
	s.herdWatch.acknowledge(memberID)
	w.WriteHeader(http.StatusNoContent)
}
