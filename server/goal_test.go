package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"shelley.exe.dev/claudetool"
	"shelley.exe.dev/db"
	"shelley.exe.dev/db/generated"
	"shelley.exe.dev/llm"
	"shelley.exe.dev/llm/predictable"
	"shelley.exe.dev/server/notifications"
)

func newGoalConversation(t *testing.T, database *db.DB) string {
	t.Helper()
	cwd := t.TempDir()
	conversation, err := database.CreateConversation(t.Context(), nil, true, &cwd, nil, db.ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return conversation.ConversationID
}

func storedGoal(t *testing.T, database *db.DB, id string) *db.Goal {
	t.Helper()
	conversation, err := database.GetConversationByID(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return db.ParseConversationOptions(conversation.ConversationOptions).Goal
}

func waitForGoal(t *testing.T, database *db.DB, id string, want func(*db.Goal) bool) *db.Goal {
	t.Helper()
	var g *db.Goal
	waitFor(t, 20*time.Second, func() bool {
		g = storedGoal(t, database, id)
		return g != nil && want(g)
	})
	return g
}

// waitForGoalSettled waits until no goal step or check of id is in
// progress, so its notices are written and its turn end announced.
func waitForGoalSettled(t *testing.T, server *Server, id string) {
	t.Helper()
	waitFor(t, 20*time.Second, func() bool { return !server.goalHeld(id) })
}

// goalNotices returns the goal notice rows in order: kind and the full text
// the agent read.
func goalNotices(t *testing.T, database *db.DB, id string) (kinds, texts []string) {
	t.Helper()
	messages, err := database.ListMessages(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range messages {
		if m.UserData == nil {
			continue
		}
		var data goalNoticeUserData
		if json.Unmarshal([]byte(*m.UserData), &data) != nil || data.GoalNotice == "" {
			continue
		}
		var msg llm.Message
		if err := json.Unmarshal([]byte(*m.LlmData), &msg); err != nil {
			t.Fatal(err)
		}
		kinds = append(kinds, data.GoalNotice)
		texts = append(texts, msg.Content[0].Text)
	}
	return kinds, texts
}

// lastTurnRequest is the newest model request of a turn (one with tools),
// not a title request.
func lastTurnRequest(t *testing.T, ps *predictable.Service) *llm.Request {
	t.Helper()
	requests := ps.GetRecentRequests()
	for i := len(requests) - 1; i >= 0; i-- {
		if len(requests[i].Tools) > 0 {
			return requests[i]
		}
	}
	t.Fatal("no turn request")
	return nil
}

func stopConversation(t *testing.T, s *Server, id string) {
	t.Helper()
	w := httptest.NewRecorder()
	s.handleCancelConversation(w, httptest.NewRequest(http.MethodPost, "/api/conversation/"+id+"/cancel", nil), id)
	if w.Code != http.StatusOK {
		t.Fatalf("stop: %d %s", w.Code, w.Body.String())
	}
}

// A claim the reviewer accepts ends the goal, and nothing starts another turn.
func TestGoalAcceptedByTheReviewer(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	id := newGoalConversation(t, database)

	postChatMessage(t, server, id, "/goal goal_done: the tests pass")
	g := waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Status == db.GoalDone })
	if g.Turns != 1 || g.Evidence != "" {
		t.Fatalf("done goal = %+v, want one turn and no pending evidence", g)
	}
	waitForGoalSettled(t, server, id)
	waitForIdle(t, server, id)
	if kinds, _ := goalNotices(t, database, id); !slices.Equal(kinds, []string{goalNoticeStart, goalNoticeAccepted}) {
		t.Fatalf("notices = %v, want the start and the acceptance", kinds)
	}
	children, err := database.GetSubagents(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(children) != 1 || db.ParseConversationOptions(children[0].ConversationOptions).Kind != db.GoalReviewKind {
		t.Fatalf("children = %d, want one goal reviewer", len(children))
	}
}

// A failing verify command sends its output back and the goal keeps going,
// turn after turn, until the turn limit pauses it.
func TestGoalVerifyFailureRunsToTheTurnLimit(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	id := newGoalConversation(t, database)

	postChatMessage(t, server, id, "/goal goal_done: it works\nverify: echo boom-output; exit 3")
	g := waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Status == db.GoalPaused })
	if g.Turns != goalTurnLimit || !strings.HasPrefix(g.Reason, "turn limit") || g.Verify != "echo boom-output; exit 3" {
		t.Fatalf("paused goal = %+v, want the turn limit after %d turns", g, goalTurnLimit)
	}
	kinds, texts := goalNotices(t, database, id)
	if len(kinds) < 3 || kinds[0] != goalNoticeStart || kinds[1] != goalNoticeRejected || kinds[2] != goalNoticeContinue {
		t.Fatalf("notices = %v, want start, rejected, then continues", kinds)
	}
	if !strings.Contains(texts[1], "boom-output") || !strings.Contains(texts[1], "exit status 3") || !strings.HasSuffix(texts[1], "Keep working.") {
		t.Fatalf("rejection = %q, want the verify output and exit status", texts[1])
	}
	if children, _ := database.GetSubagents(t.Context(), id); len(children) != 0 {
		t.Fatalf("a reviewer ran after a failing verify command")
	}
}

// A reviewer's NOT DONE sends its reasons back and the goal keeps going;
// Stop pauses it.
func TestGoalRejectedByTheReviewer(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	id := newGoalConversation(t, database)

	postChatMessage(t, server, id, "/goal goal_done: reject me")
	waitFor(t, 20*time.Second, func() bool {
		kinds, _ := goalNotices(t, database, id)
		return slices.Contains(kinds, goalNoticeRejected)
	})
	_, texts := goalNotices(t, database, id)
	if !strings.Contains(texts[1], "VERDICT: NOT DONE") {
		t.Fatalf("rejection = %q, want the reviewer's reasons", texts[1])
	}
	stopConversation(t, server, id)
	g := waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Status == db.GoalPaused })
	if g.Reason != "stopped by you" {
		t.Fatalf("reason = %q, want stopped by you", g.Reason)
	}
}

// A reply ending in a BLOCKED: line pauses the goal with what the agent needs.
func TestGoalBlockedPauses(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	id := newGoalConversation(t, database)

	postChatMessage(t, server, id, "/goal echo: BLOCKED: need an API key")
	g := waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Status == db.GoalPaused })
	if g.Reason != "blocked, waiting for you: need an API key" || g.Turns != 0 {
		t.Fatalf("paused goal = %+v, want blocked before counting the turn", g)
	}
}

// /goal off stops the goal, tells the agent, and takes goal_done away.
func TestGoalOffTellsTheAgent(t *testing.T) {
	t.Parallel()
	server, database, ps := newTestServer(t)
	id := newGoalConversation(t, database)

	postChatMessage(t, server, id, "/goal echo: BLOCKED: need a decision")
	waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Status == db.GoalPaused })
	waitForGoalSettled(t, server, id)
	waitForIdle(t, server, id)
	if !slices.ContainsFunc(lastTurnRequest(t, ps).Tools, func(tool *llm.Tool) bool { return tool.Name == claudetool.GoalDoneName }) {
		t.Fatal("goal_done missing while the goal was set")
	}

	postChatMessage(t, server, id, "/goal off")
	if g := storedGoal(t, database, id); g.Status != db.GoalOff {
		t.Fatalf("status = %q, want off", g.Status)
	}
	postChatMessage(t, server, id, "echo: ok")
	waitForIdle(t, server, id)
	req := lastTurnRequest(t, ps)
	if slices.ContainsFunc(req.Tools, func(tool *llm.Tool) bool { return tool.Name == claudetool.GoalDoneName }) {
		t.Fatal("goal_done still offered after /goal off")
	}
	var told bool
	for _, m := range req.Messages {
		for _, c := range m.Content {
			told = told || strings.Contains(c.Text, "[Goal stopped by the user]")
		}
	}
	if !told {
		t.Fatal("the agent was not told the goal stopped")
	}
	if kinds, _ := goalNotices(t, database, id); !slices.Equal(kinds, []string{goalNoticeStart, goalNoticePaused, goalNoticeOff}) {
		t.Fatalf("notices = %v, want start, paused, then off", kinds)
	}
}

// A turn started by a background job notice does not advance the goal; the
// user's next message does.
func TestGoalBackgroundTurnDoesNotAdvance(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	id := newGoalConversation(t, database)

	postChatMessage(t, server, id, "echo: ready")
	waitForIdle(t, server, id)
	manager, err := server.getOrCreateConversationManager(t.Context(), id, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := manager.writeGoal(t.Context(), func(o *db.ConversationOptions) bool {
		o.Goal = &db.Goal{Objective: "ship it", Status: db.GoalActive, Limit: goalTurnLimit, Generation: 1}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	job := claudetool.BackgroundJob{ID: "job-1", ConversationID: id, Command: "make"}
	if err := server.queueBackgroundJobNotice(t.Context(), job, backgroundJobUserData{BackgroundJobID: "job-1", Command: "make", Text: `<background_job id="job-1"> finished: ok`}); err != nil {
		t.Fatal(err)
	}
	waitForMessageContaining(t, database, id, "Noted: the background job finished.", 10*time.Second)
	waitForIdle(t, server, id)

	postChatMessage(t, server, id, "echo: keep going")
	waitFor(t, 20*time.Second, func() bool {
		kinds, _ := goalNotices(t, database, id)
		return slices.Contains(kinds, goalNoticeContinue)
	})
	_, texts := goalNotices(t, database, id)
	if !strings.HasPrefix(texts[0], "[Goal: turn 2 of 25]") {
		t.Fatalf("first continue = %q, want turn 2: only the user's turn counts", texts[0])
	}
	stopConversation(t, server, id)
}

// A restart pauses live goals; finished ones stay as they are.
func TestGoalPausedAfterRestart(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	live, done := newGoalConversation(t, database), newGoalConversation(t, database)
	for id, status := range map[string]string{live: db.GoalChecking, done: db.GoalDone} {
		if _, _, err := database.ModifyConversationOptions(t.Context(), id, func(o *db.ConversationOptions) bool {
			o.Goal = &db.Goal{Objective: "x", Status: status, Evidence: "claimed", Limit: goalTurnLimit, Generation: 1}
			return true
		}); err != nil {
			t.Fatal(err)
		}
	}
	server.pauseGoalsAfterRestart(t.Context())
	if g := storedGoal(t, database, live); g.Status != db.GoalPaused || g.Reason != "Shelley restarted" || g.Evidence != "" {
		t.Fatalf("live goal after restart = %+v, want paused", g)
	}
	if g := storedGoal(t, database, done); g.Status != db.GoalDone {
		t.Fatalf("done goal after restart = %+v, want unchanged", g)
	}
}

func TestParseGoalCommand(t *testing.T) {
	for _, tc := range []struct {
		message string
		want    goalCommand
		ok      bool
	}{
		{"/goal", goalCommand{action: "status"}, true},
		{"/goal off", goalCommand{action: "off"}, true},
		{" /goal resume ", goalCommand{action: "resume"}, true},
		{"/goal fix the build\nverify: make test", goalCommand{action: "start", objective: "fix the build", verify: "make test"}, true},
		{"/goal fix it\nthen document it", goalCommand{action: "start", objective: "fix it\nthen document it"}, true},
		{"/goals", goalCommand{}, false},
		{"set a /goal", goalCommand{}, false},
	} {
		got, ok := parseGoalCommand(tc.message)
		if ok != tc.ok || got != tc.want {
			t.Errorf("parseGoalCommand(%q) = %+v, %v; want %+v, %v", tc.message, got, ok, tc.want, tc.ok)
		}
	}
}

func TestGoalAccepted(t *testing.T) {
	for reply, want := range map[string]bool{
		"All good.\nVERDICT: DONE":       true,
		"All good.\n**VERDICT: DONE**  ": true,
		"VERDICT: NOT DONE":              false,
		"VERDICT: DONE\nBut one thing.":  false,
		"":                               false,
	} {
		if got := goalAccepted(reply); got != want {
			t.Errorf("goalAccepted(%q) = %v, want %v", reply, got, want)
		}
	}
}

// A fork does not inherit the goal: it would run goal turns of its own.
func TestForkDropsTheGoal(t *testing.T) {
	server, database, _ := newTestServer(t)
	id := newGoalConversation(t, database)
	postChatMessage(t, server, id, "echo: hi")
	waitForIdle(t, server, id)
	if _, _, err := database.ModifyConversationOptions(t.Context(), id, func(o *db.ConversationOptions) bool {
		o.Goal = &db.Goal{Objective: "say hi", Status: db.GoalActive, Limit: 3, Generation: 1}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	msgs, err := database.ListMessages(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	fork, err := database.ForkConversation(t.Context(), id, msgs[len(msgs)-1].SequenceID)
	if err != nil {
		t.Fatal(err)
	}
	if g := storedGoal(t, database, fork.ConversationID); g != nil {
		t.Fatalf("fork goal = %+v, want none", g)
	}
	postChatMessage(t, server, fork.ConversationID, "echo: in the fork")
	waitForIdle(t, server, fork.ConversationID)
	if kinds, _ := goalNotices(t, database, fork.ConversationID); len(kinds) != 0 {
		t.Fatalf("fork got goal notices %v", kinds)
	}
	if g := storedGoal(t, database, id); g == nil || g.Status != db.GoalActive {
		t.Fatalf("source goal = %+v, want it still active", g)
	}
}

// reviewerTools returns the tool names of the goal reviewer's request.
func reviewerTools(t *testing.T, ps *predictable.Service) []string {
	t.Helper()
	for _, req := range ps.GetRecentRequests() {
		for _, m := range req.Messages {
			for _, c := range m.Content {
				if strings.Contains(c.Text, llm.GoalReviewPrefix) {
					var names []string
					for _, tool := range req.Tools {
						names = append(names, tool.Name)
					}
					slices.Sort(names)
					return names
				}
			}
		}
	}
	t.Fatal("no reviewer request")
	return nil
}

// The reviewer runs checks and reads the work, without edit tools, and
// gets no tool its conversation may not use.
func TestGoalReviewerHasNoEditTools(t *testing.T) {
	for _, tc := range []struct {
		name      string
		overrides map[string]string
		bash      bool
	}{
		{"default tools", nil, true},
		{"bash off", map[string]string{"bash": "off"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, database, ps := newTestServer(t)
			cwd := t.TempDir()
			conversation, err := database.CreateConversation(t.Context(), nil, true, &cwd, nil, db.ConversationOptions{ToolOverrides: tc.overrides})
			if err != nil {
				t.Fatal(err)
			}
			id := conversation.ConversationID
			postChatMessage(t, server, id, "/goal goal_done: the tests pass")
			waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Status == db.GoalDone })
			tools := reviewerTools(t, ps)
			if slices.Contains(tools, "patch") || slices.Contains(tools, "bash") != tc.bash {
				t.Fatalf("reviewer tools = %v, want no patch and bash %v", tools, tc.bash)
			}
			for _, name := range tools {
				if name != "bash" && name != "read_code" && name != "read_image" {
					t.Fatalf("reviewer tools = %v, want only bash, read_code and read_image", tools)
				}
			}
		})
	}
}

// The reviewer's bash cannot change the work: a write it tries fails, and
// the goal is not accepted on it.
func TestGoalReviewerCannotWrite(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	// Outside the temp directories, which the reviewer may write.
	_, file, _, _ := runtime.Caller(0)
	cwd, err := os.MkdirTemp(filepath.Dir(file), "goal-reviewer-wd-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(cwd) })
	conversation, err := database.CreateConversation(t.Context(), nil, true, &cwd, nil, db.ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	id := conversation.ConversationID

	postChatMessage(t, server, id, "/goal goal_done: reviewer runs: touch reviewer-was-here")
	waitFor(t, 20*time.Second, func() bool {
		kinds, _ := goalNotices(t, database, id)
		return slices.Contains(kinds, goalNoticeRejected)
	})
	if _, err := os.Stat(filepath.Join(cwd, "reviewer-was-here")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the reviewer wrote to the working directory: %v", err)
	}
	stopConversation(t, server, id)
	waitForGoalSettled(t, server, id)
}

// A verify command that passes passes, even when it leaves a child behind
// holding its output, and the child does not outlive the check.
func TestGoalVerifyKillsLeftoverChildren(t *testing.T) {
	dir := t.TempDir()
	out, err := runGoalVerify(t.Context(), nil, dir, "sleep 30 & echo $! > child.pid; echo passed")
	if err != nil || out != "passed\n" {
		t.Fatalf("verify = %q, %v; want it passed", out, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "child.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, func() bool { return syscall.Kill(pid, 0) != nil })

	out, err = runGoalVerify(t.Context(), nil, dir, "head -c 10000 /dev/zero | tr '\\0' x; echo; echo the-end; exit 4")
	if err == nil || !strings.HasPrefix(out, "[first part cut]\n") || !strings.HasSuffix(out, "the-end\n") || len(out) > 4100 {
		t.Fatalf("verify = %d bytes ending %q, %v; want the cut end and the failure", len(out), out[max(len(out)-20, 0):], err)
	}
}

// A goal run announces its end once, when it stops, not at every goal turn.
func TestGoalRunAnnouncesItsEndOnce(t *testing.T) {
	for _, tc := range []struct {
		name, message string
		want          string
	}{
		{"turn limit", "/goal echo: hi", db.GoalPaused},
		{"accepted", "/goal goal_done: the tests pass", db.GoalDone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, database, _ := newTestServer(t)
			turnEnds := recordTurnEnds(t, server)
			id := newGoalConversation(t, database)
			postChatMessage(t, server, id, tc.message)
			waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Status == tc.want })
			waitForGoalSettled(t, server, id)
			waitForIdle(t, server, id)
			// The turn end that found the goal stopped may still be on its
			// way: it goes out with the idle state, apart from the goal step.
			waitFor(t, 10*time.Second, func() bool { return turnEnds.count() >= 1 })
			if n := turnEnds.count(); n != 1 {
				t.Fatalf("turn-end notifications = %d, want 1", n)
			}
			if reply := finalResponse(t, turnEnds.events[0]); reply == "" {
				t.Fatal("the notification quotes no reply")
			}
		})
	}
}

// finalResponse is the agent's reply an end-of-turn notification quotes.
func finalResponse(t *testing.T, event notifications.Event) string {
	t.Helper()
	raw, err := json.Marshal(event.Payload)
	if err != nil {
		t.Fatal(err)
	}
	var payload notifications.AgentDonePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	return payload.FinalResponse
}

// Stop pauses the goal and leaves nothing held, so the conversation's
// manager can be cleaned up.
func TestGoalStopLeavesNothingHeld(t *testing.T) {
	server, database, _ := newTestServer(t)
	id := newGoalConversation(t, database)
	postChatMessage(t, server, id, "/goal bash: sleep 30")
	waitFor(t, 10*time.Second, func() bool {
		conversation, err := database.GetConversationByID(t.Context(), id)
		return err == nil && conversation.AgentWorking
	})
	stopConversation(t, server, id)
	g := waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Status == db.GoalPaused })
	if g.Reason != "stopped by you" {
		t.Fatalf("goal = %+v, want it paused by Stop", g)
	}
	waitForIdle(t, server, id)
	waitForGoalSettled(t, server, id)
}

// /goal as a draft's first message sets the goal on the conversation the
// draft becomes.
func TestGoalAsADraftsFirstMessage(t *testing.T) {
	server, database, _ := newTestServer(t)
	cwd := t.TempDir()
	draft, err := database.CreateDraftConversation(t.Context(), &cwd, nil, db.ConversationOptions{}, "")
	if err != nil {
		t.Fatal(err)
	}
	postChatMessage(t, server, draft.ConversationID, "/goal goal_done: the tests pass")
	waitForGoal(t, database, draft.ConversationID, func(g *db.Goal) bool { return g.Status == db.GoalDone })
}

// A goal waiting on delegated work says what it waits on, and goes on when
// that work ends, even without waking the conversation.
func TestGoalWaitsVisiblyOnDelegatedWork(t *testing.T) {
	for _, notify := range []bool{true, false} {
		t.Run(fmt.Sprintf("notifications %v", notify), func(t *testing.T) {
			server, database, _ := newTestServer(t)
			turnEnds := recordTurnEnds(t, server)
			cwd := t.TempDir()
			conversation, err := database.CreateConversation(t.Context(), nil, true, &cwd, nil, db.ConversationOptions{DisableNotifications: !notify})
			if err != nil {
				t.Fatal(err)
			}
			id := conversation.ConversationID
			if err := server.recordBackgroundJob(t.Context(), claudetool.BackgroundJob{ID: "job1", ConversationID: id, Command: "npm run dev\nmore"}); err != nil {
				t.Fatal(err)
			}
			postChatMessage(t, server, id, "/goal echo: working")
			g := waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Waiting != "" })
			if g.Waiting != "background job: npm run dev …" || g.Turns != 0 || g.Status != db.GoalActive {
				t.Fatalf("goal = %+v, want it active, waiting on the job", g)
			}
			if n := turnEnds.count(); n != 0 {
				t.Fatalf("turn-end notifications while waiting = %d, want 0", n)
			}

			if err := database.QueriesTx(t.Context(), func(q *generated.Queries) error {
				return q.MarkBackgroundJobNotified(t.Context(), "job1")
			}); err != nil {
				t.Fatal(err)
			}
			server.settleTurnEnds(id)
			g = waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Status == db.GoalPaused })
			if g.Waiting != "" || g.Turns != goalTurnLimit {
				t.Fatalf("goal = %+v, want it run to the turn limit with no wait", g)
			}
			waitForGoalSettled(t, server, id)
			waitForIdle(t, server, id)
			want := 0
			if notify {
				want = 1
			}
			if n := turnEnds.count(); n != want {
				t.Fatalf("turn-end notifications = %d, want %d", n, want)
			}
		})
	}
}

// With a wait limit, a goal waiting on a job that never ends stops waiting
// on it once the limit passes and gives the agent a turn that says so; the
// job keeps running and the goal never waits on it again.
func TestGoalStopsWaitingAfterTheLimit(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	if err := database.SetFeatureFlagOverride(t.Context(), FlagGoalWaitLimitMinutes.Name, "0.001"); err != nil {
		t.Fatal(err)
	}
	id := newGoalConversation(t, database)
	if err := server.recordBackgroundJob(t.Context(), claudetool.BackgroundJob{ID: "dev", ConversationID: id, Command: "npm run dev"}); err != nil {
		t.Fatal(err)
	}
	// An idle subagent holds nothing, so the goal neither waits on it nor
	// gives it up: delegating to it again later is waited for.
	if _, err := database.CreateSubagentConversation(t.Context(), "helper", id, nil); err != nil {
		t.Fatal(err)
	}
	postChatMessage(t, server, id, "/goal echo: working")
	g := waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Status == db.GoalPaused })
	if g.Reason != fmt.Sprintf("turn limit, %d turns", goalTurnLimit) || g.WaitExpired != "background job: npm run dev" || !slices.Equal(g.WaitIgnored, []string{"dev"}) {
		t.Fatalf("goal = %+v, want it run to the turn limit after it stopped waiting on the job", g)
	}
	kinds, texts := goalNotices(t, database, id)
	stopped := 0
	for i, text := range texts {
		if kinds[i] == goalNoticeContinue && strings.Contains(text, "stopped waiting on background job: npm run dev, which still runs after 0.001 minutes") {
			stopped++
		}
	}
	if stopped != 1 {
		t.Fatalf("notices = %q, want one that stopped waiting on the job", texts)
	}
	var running []generated.BackgroundJob
	if err := database.Queries(t.Context(), func(q *generated.Queries) (err error) {
		running, err = q.ListRunningBackgroundJobs(t.Context(), id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(running) != 1 {
		t.Fatalf("running jobs = %+v, want the job still running", running)
	}
	waitForGoalSettled(t, server, id)
}

// Work the goal starts waiting on after other work ended gets the whole
// wait limit of its own, not what was left of the earlier wait, whether
// the agent's turn ends before the earlier limit passes or the earlier
// limit's timer finds the new work first.
func TestGoalWaitLimitRestartsForNewWork(t *testing.T) {
	for _, turnEnds := range []bool{true, false} {
		t.Run(fmt.Sprintf("turn ends %v", turnEnds), func(t *testing.T) {
			t.Parallel()
			const limit = 3 * time.Second
			server, database, _ := newTestServer(t)
			if err := database.SetFeatureFlagOverride(t.Context(), FlagGoalWaitLimitMinutes.Name, "0.05"); err != nil {
				t.Fatal(err)
			}
			id := newGoalConversation(t, database)
			if err := server.recordBackgroundJob(t.Context(), claudetool.BackgroundJob{ID: "build", ConversationID: id, Command: "make build"}); err != nil {
				t.Fatal(err)
			}
			postChatMessage(t, server, id, "/goal echo: working")
			g := waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Waiting == "background job: make build" })
			firstWait := g.WaitingSince

			// Most of the limit later, the build ends and the agent starts the tests.
			time.Sleep(time.Until(firstWait.Add(limit * 2 / 3)))
			if err := database.QueriesTx(t.Context(), func(q *generated.Queries) error {
				return q.MarkBackgroundJobNotified(t.Context(), "build")
			}); err != nil {
				t.Fatal(err)
			}
			if err := server.recordBackgroundJob(t.Context(), claudetool.BackgroundJob{ID: "tests", ConversationID: id, Command: "go test ./..."}); err != nil {
				t.Fatal(err)
			}
			if turnEnds {
				server.afterGoalTurn(id)
			}

			// Past the first wait's limit, the tests are waited on.
			time.Sleep(time.Until(firstWait.Add(limit + time.Second/2)))
			g = storedGoal(t, database, id)
			if g.WaitExpired != "" || g.Waiting != "background job: go test ./..." {
				t.Fatalf("goal = %+v, want it still waiting on the tests", g)
			}
			secondWait := g.WaitingSince
			g = waitForGoal(t, database, id, func(g *db.Goal) bool { return g.WaitExpired != "" })
			if g.WaitExpired != "background job: go test ./..." || !slices.Equal(g.WaitIgnored, []string{"tests"}) {
				t.Fatalf("goal = %+v, want it to stop waiting on the tests", g)
			}
			if waited := time.Since(secondWait); waited < limit {
				t.Fatalf("stopped waiting on the tests after %v, want at least %v", waited, limit)
			}
			waitForGoalSettled(t, server, id)
		})
	}
}

// gatedVerify starts a goal whose verify command blocks until release is
// called, in a new conversation. It returns the conversation and the verify
// command's process id once the check runs. The command opens the gate
// before it writes its pid, so a release after that always reaches it.
func gatedVerify(t *testing.T, server *Server, database *db.DB) (id string, pid int, release func()) {
	t.Helper()
	cwd := t.TempDir()
	gate := filepath.Join(cwd, "gate")
	if err := syscall.Mkfifo(gate, 0o600); err != nil {
		t.Fatal(err)
	}
	release = func() {
		if f, err := os.OpenFile(gate, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			f.Write([]byte{'\n'})
			f.Close()
		}
	}
	t.Cleanup(release)
	conversation, err := database.CreateConversation(t.Context(), nil, true, &cwd, nil, db.ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	id = conversation.ConversationID
	postChatMessage(t, server, id, "/goal goal_done: done\nverify: exec 3<>gate; echo $$ > verify.pid; head -c 1 <&3")
	waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Status == db.GoalChecking })
	waitFor(t, 10*time.Second, func() bool {
		raw, err := os.ReadFile(filepath.Join(cwd, "verify.pid"))
		if err != nil {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(raw)))
		return err == nil
	})
	return id, pid, release
}

// /goal off during a check stops the verify command, sends no verdict, and
// announces the turn end the check held back.
func TestGoalOffDuringACheck(t *testing.T) {
	server, database, _ := newTestServer(t)
	turnEnds := recordTurnEnds(t, server)
	id, pid, _ := gatedVerify(t, server, database)

	postChatMessage(t, server, id, "/goal off")
	waitForGoalSettled(t, server, id)
	waitFor(t, 5*time.Second, func() bool { return syscall.Kill(pid, 0) != nil })
	if g := storedGoal(t, database, id); g.Status != db.GoalOff {
		t.Fatalf("goal = %+v, want off", g)
	}
	waitForIdle(t, server, id)
	if kinds, _ := goalNotices(t, database, id); !slices.Equal(kinds, []string{goalNoticeStart, goalNoticeOff}) {
		t.Fatalf("notices = %v, want start then off", kinds)
	}
	if n := turnEnds.count(); n != 1 {
		t.Fatalf("turn-end notifications = %d, want 1", n)
	}
}

// The user can talk to the agent during a check; that turn does not count
// toward the goal, and the check's verdict still applies.
func TestGoalUserMessageDuringACheck(t *testing.T) {
	server, database, _ := newTestServer(t)
	turnEnds := recordTurnEnds(t, server)
	id, _, release := gatedVerify(t, server, database)

	postChatMessage(t, server, id, "echo: still here")
	waitForMessageContaining(t, database, id, "still here", 10*time.Second)
	waitForIdle(t, server, id)
	if g := storedGoal(t, database, id); g.Status != db.GoalChecking || g.Turns != 1 {
		t.Fatalf("goal = %+v, want it still checking after one goal turn", g)
	}

	release()
	g := waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Status == db.GoalDone })
	if g.Turns != 1 {
		t.Fatalf("goal = %+v, want one goal turn", g)
	}
	waitForGoalSettled(t, server, id)
	waitForIdle(t, server, id)
	if kinds, _ := goalNotices(t, database, id); !slices.Equal(kinds, []string{goalNoticeStart, goalNoticeAccepted}) {
		t.Fatalf("notices = %v, want start then accepted", kinds)
	}
	if n := turnEnds.count(); n != 1 {
		t.Fatalf("turn-end notifications = %d, want 1", n)
	}
}
