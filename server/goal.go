package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"shelley.exe.dev/claudetool"
	"shelley.exe.dev/db"
	"shelley.exe.dev/db/generated"
	"shelley.exe.dev/llm"
)

// Goal mode: the user sets an objective with /goal, the agent works toward it
// turn after turn, and when it calls goal_done Shelley runs the goal's verify
// command and then a reviewer with a fresh context. Only the reviewer's
// "VERDICT: DONE" ends the goal; the agent never grades its own work.

const (
	goalTurnLimit     = 25
	goalVerifyTimeout = 600 * time.Second
	goalReviewTimeout = 30 * time.Minute
	goalTextCap       = 4000
)

// Kinds of goal notice rows (user_data.goal_notice). Each is a user-role row
// the agent reads; the UI shows its text as a status line.
const (
	goalNoticeStart    = "start"
	goalNoticeContinue = "continue"
	goalNoticeRejected = "rejected"
	goalNoticeResume   = "resume"
	goalNoticeOff      = "off"
	goalNoticeAccepted = "accepted"
	goalNoticePaused   = "paused"
)

// goalNoticeUserData marks a goal notice. Text is what the user sees.
type goalNoticeUserData struct {
	GoalNotice string `json:"goal_notice"`
	Text       string `json:"text"`
}

// goalRun is the process's state for one conversation's goal. It outlives
// the conversation's manager; Cleanup keeps the manager while a run holds.
type goalRun struct {
	// armed is set when a message that advances a live goal went in (the
	// user's, or a goal notice) and cleared when its turn is checked.
	// Background job and subagent turns never arm it.
	armed bool
	// steps counts goal steps in progress: from taking the arm until the
	// next notice is sent or the goal stops, including a check. While armed
	// or stepping, the goal will start another turn, so the conversation's
	// turn end is not announced yet.
	steps int
	// check is the running verify command and reviewer, if any.
	check *goalCheck
}

type goalCheck struct{ cancel context.CancelFunc }

func (s *Server) goalRunLocked(conversationID string) *goalRun {
	if s.goals == nil {
		s.goals = map[string]*goalRun{}
	}
	run := s.goals[conversationID]
	if run == nil {
		run = &goalRun{}
		s.goals[conversationID] = run
	}
	return run
}

// armGoal arms cm's goal, if it is live, for the end of the turn about to run.
func (s *Server) armGoal(cm *ConversationManager) {
	if !cm.goal().Live() {
		return
	}
	s.goalsMu.Lock()
	defer s.goalsMu.Unlock()
	s.goalRunLocked(cm.conversationID).armed = true
}

func (s *Server) goalArmed(conversationID string) bool {
	s.goalsMu.Lock()
	defer s.goalsMu.Unlock()
	run := s.goals[conversationID]
	return run != nil && run.armed
}

// takeGoalArm disarms the goal and reports whether it was armed, so only one
// turn end checks it. Taking it starts a goal step; endGoalStep ends it.
func (s *Server) takeGoalArm(conversationID string) bool {
	s.goalsMu.Lock()
	defer s.goalsMu.Unlock()
	run := s.goals[conversationID]
	if run == nil || !run.armed {
		return false
	}
	run.armed = false
	run.steps++
	return true
}

// endGoalStep ends a goal step and announces the turn end it held back, if
// the conversation is idle now.
func (s *Server) endGoalStep(cm *ConversationManager) {
	live := cm.goal().Live()
	s.goalsMu.Lock()
	if run := s.goals[cm.conversationID]; run != nil {
		run.steps--
		if !live {
			run.armed = false
		}
	}
	s.goalsMu.Unlock()
	s.announceSettledTurnEnds(cm.conversationID)
	s.goalsMu.Lock()
	if run := s.goals[cm.conversationID]; run != nil && !run.armed && run.steps == 0 && run.check == nil {
		delete(s.goals, cm.conversationID)
	}
	s.goalsMu.Unlock()
}

// goalWillRun reports whether goal g of conversationID will start another
// turn: it is live and armed, being stepped, or being checked.
func (s *Server) goalWillRun(conversationID string, g *db.Goal) bool {
	if !g.Live() {
		return false
	}
	if g.Status == db.GoalChecking {
		return true
	}
	s.goalsMu.Lock()
	defer s.goalsMu.Unlock()
	run := s.goals[conversationID]
	return run != nil && (run.armed || run.steps > 0)
}

// goalHeld reports whether conversationID has goal work in progress, which
// needs its manager.
func (s *Server) goalHeld(conversationID string) bool {
	s.goalsMu.Lock()
	defer s.goalsMu.Unlock()
	run := s.goals[conversationID]
	return run != nil && (run.armed || run.steps > 0 || run.check != nil)
}

// disarmGoal forgets the arm of a goal that stopped.
func (s *Server) disarmGoal(conversationID string) {
	s.goalsMu.Lock()
	defer s.goalsMu.Unlock()
	if run := s.goals[conversationID]; run != nil {
		run.armed = false
		if run.steps == 0 && run.check == nil {
			delete(s.goals, conversationID)
		}
	}
}

func (s *Server) cancelGoalCheck(conversationID string) {
	s.goalsMu.Lock()
	defer s.goalsMu.Unlock()
	if run := s.goals[conversationID]; run != nil && run.check != nil {
		run.check.cancel()
		run.check = nil
	}
}

// goal returns a copy of the conversation's goal, or nil.
func (cm *ConversationManager) goal() *db.Goal {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	if cm.conversationOptions.Goal == nil {
		return nil
	}
	g := *cm.conversationOptions.Goal
	return &g
}

// goalHasTool reports whether a conversation with goal g gets goal_done.
func goalHasTool(g *db.Goal) bool {
	return g != nil && (g.Live() || g.Status == db.GoalPaused)
}

// writeGoal atomically changes the stored options with modify, which
// reports whether it changed anything, mirrors them in memory and tells the
// UI, whose goal status line reads them.
func (cm *ConversationManager) writeGoal(ctx context.Context, modify func(*db.ConversationOptions) bool) (db.ConversationOptions, bool, error) {
	opts, changed, err := cm.db.ModifyConversationOptions(ctx, cm.conversationID, modify)
	if err != nil || !changed {
		return opts, changed, err
	}
	cm.mu.Lock()
	cm.conversationOptions = opts
	cm.mu.Unlock()
	if conversation, err := cm.db.GetConversationByID(ctx, cm.conversationID); err == nil {
		cm.broadcastStream(StreamResponse{Conversation: conversation})
	}
	return opts, true, nil
}

// writeGoalIdle is writeGoal for a change to whether goal_done exists: it
// refuses mid-turn and drops the loop so the next turn is built with the
// right tools.
func (cm *ConversationManager) writeGoalIdle(ctx context.Context, modify func(*db.ConversationOptions) bool) (bool, error) {
	var changed bool
	err := cm.resetLoopAfter(false, func() error {
		if cm.IsAgentWorking() {
			return errAgentWorking
		}
		var err error
		_, changed, err = cm.writeGoal(ctx, modify)
		return err
	})
	return changed, err
}

// goalClaimer records goal_done claims for the conversation's goal.
type goalClaimer struct{ cm *ConversationManager }

func (c goalClaimer) ClaimGoal(ctx context.Context, evidence string) error {
	_, changed, err := c.cm.writeGoal(ctx, func(o *db.ConversationOptions) bool {
		if o.Goal == nil || o.Goal.Status != db.GoalActive {
			return false
		}
		o.Goal.Evidence = capText(evidence)
		return true
	})
	if err != nil {
		return err
	}
	if !changed {
		return errors.New("no goal is active")
	}
	return nil
}

// goalCommand is a parsed /goal message.
type goalCommand struct {
	action    string // "status", "start", "off" or "resume"
	objective string
	verify    string
}

// parseGoalCommand parses "/goal", "/goal off", "/goal resume" and
// "/goal <objective>" with an optional last line "verify: <command>".
func parseGoalCommand(message string) (goalCommand, bool) {
	message = strings.TrimSpace(message)
	rest, ok := strings.CutPrefix(message, "/goal")
	if !ok || (rest != "" && !strings.ContainsAny(rest[:1], " \t\r\n")) {
		return goalCommand{}, false
	}
	rest = strings.TrimSpace(rest)
	switch rest {
	case "":
		return goalCommand{action: "status"}, true
	case "off", "resume":
		return goalCommand{action: rest}, true
	}
	cmd := goalCommand{action: "start", objective: rest}
	if i := strings.LastIndex(rest, "\n"); i >= 0 {
		last := strings.TrimSpace(rest[i+1:])
		if verify, ok := strings.CutPrefix(last, "verify:"); ok {
			cmd.objective = strings.TrimSpace(rest[:i])
			cmd.verify = strings.TrimSpace(verify)
		}
	}
	return cmd, true
}

// handleGoalCommand runs a /goal message and writes the reply. created is
// the conversation's id when the message started it (the new-conversation
// endpoint answers with it), else "". It reports false for other messages.
func (s *Server) handleGoalCommand(ctx context.Context, w http.ResponseWriter, manager *ConversationManager, service llm.Service, modelID, message, created string) bool {
	cmd, ok := parseGoalCommand(message)
	if !ok {
		return false
	}
	reply := func(status string) {
		if created != "" {
			writeJSON(w, http.StatusCreated, map[string]string{"status": status, "conversation_id": created})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"status": status})
	}
	if manager.role != roleTopLevel {
		http.Error(w, "/goal works only in a top-level conversation", http.StatusBadRequest)
		return true
	}
	var err error
	switch cmd.action {
	case "status":
		if err := manager.recordModelCommandInfo(ctx, goalStatusText(manager.goal())); err != nil {
			s.internalError(w, "Failed to record the goal status", err, "conversationID", manager.conversationID)
			return true
		}
		reply("goal-command")
		return true
	case "start":
		err = s.startGoal(ctx, manager, service, modelID, cmd)
	case "resume":
		err = s.resumeGoal(ctx, manager, service, modelID)
	case "off":
		err = s.stopGoal(ctx, manager)
	}
	switch {
	case errors.Is(err, errAgentWorking):
		http.Error(w, "Finish or stop the current turn first, then send the /goal command again.", http.StatusConflict)
	case errors.Is(err, errNoGoal), errors.Is(err, errNoGoalToStop):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, errConversationModelMismatch):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case err != nil:
		s.internalError(w, "Failed to run the /goal command", err, "conversationID", manager.conversationID)
	case cmd.action == "off":
		reply("goal-command")
	default:
		reply("accepted")
	}
	return true
}

var (
	errNoGoal       = errors.New("there is no paused goal to resume")
	errNoGoalToStop = errors.New("no goal is set")
)

func (s *Server) startGoal(ctx context.Context, cm *ConversationManager, service llm.Service, modelID string, cmd goalCommand) error {
	waitLimit, err := flagValue[float64](ctx, s, FlagGoalWaitLimitMinutes)
	if err != nil {
		return err
	}
	var hadTool bool
	_, err = cm.writeGoalIdle(ctx, func(o *db.ConversationOptions) bool {
		hadTool = goalHasTool(o.Goal)
		generation := 1
		if o.Goal != nil {
			generation = o.Goal.Generation + 1
		}
		o.Goal = &db.Goal{Objective: cmd.objective, Verify: cmd.verify, Status: db.GoalActive, Limit: goalTurnLimit, Generation: generation, WaitLimit: waitLimit}
		return true
	})
	if err != nil {
		return err
	}
	s.cancelGoalCheck(cm.conversationID)
	if !hadTool {
		if err := cm.recordModelChangeMarker(ctx, ModelChangeUserData{ToolsOn: []string{claudetool.GoalDoneName}, Text: "Enabled the goal_done tool for the goal."}); err != nil {
			cm.logger.Error("goal_done enabled, but its marker was not recorded", "error", err)
		}
	}
	display := "Goal set: " + cmd.objective
	if cmd.verify != "" {
		display += ". Verify command: " + cmd.verify
	}
	return s.acceptGoalNotice(ctx, cm, service, modelID, goalNoticeStart, goalStartText(cmd.objective, cmd.verify), display)
}

func (s *Server) resumeGoal(ctx context.Context, cm *ConversationManager, service llm.Service, modelID string) error {
	if cm.IsAgentWorking() {
		return errAgentWorking
	}
	waitLimit, err := flagValue[float64](ctx, s, FlagGoalWaitLimitMinutes)
	if err != nil {
		return err
	}
	opts, changed, err := cm.writeGoal(ctx, func(o *db.ConversationOptions) bool {
		if o.Goal == nil || o.Goal.Status != db.GoalPaused {
			return false
		}
		o.Goal.Status, o.Goal.Reason, o.Goal.Evidence, o.Goal.Waiting, o.Goal.Turns = db.GoalActive, "", "", "", 0
		o.Goal.WaitLimit = waitLimit
		o.Goal.Generation++
		return true
	})
	if err != nil {
		return err
	}
	if !changed {
		return errNoGoal
	}
	return s.acceptGoalNotice(ctx, cm, service, modelID, goalNoticeResume, goalResumeText(opts.Goal.Objective), "Goal resumed: "+opts.Goal.Objective)
}

func (s *Server) stopGoal(ctx context.Context, cm *ConversationManager) error {
	changed, err := cm.writeGoalIdle(ctx, func(o *db.ConversationOptions) bool {
		if o.Goal == nil || o.Goal.Status == db.GoalOff || o.Goal.Status == db.GoalDone {
			return false
		}
		o.Goal.Status, o.Goal.Reason, o.Goal.Evidence, o.Goal.Waiting = db.GoalOff, "", "", ""
		o.Goal.Generation++
		return true
	})
	if err != nil {
		return err
	}
	if !changed {
		return errNoGoalToStop
	}
	s.cancelGoalCheck(cm.conversationID)
	s.disarmGoal(cm.conversationID)
	// Before the row: the notification quotes the agent's reply after the
	// last user row.
	s.announceSettledTurnEnds(cm.conversationID)
	// The loop is gone, so the next turn reads this row from the log.
	created, err := cm.db.CreateMessage(ctx, db.CreateMessageParams{
		ConversationID: cm.conversationID,
		Type:           db.MessageTypeUser,
		LLMData:        llm.UserStringMessage("[Goal stopped by the user] The goal no longer applies, and goal_done is gone."),
		UserData:       goalNoticeUserData{GoalNotice: goalNoticeOff, Text: "Goal stopped."},
		UsageData:      llm.Usage{},
	})
	if err != nil {
		return fmt.Errorf("record the goal stop: %w", err)
	}
	return cm.publishCreated(ctx, *created)
}

// acceptGoalNotice starts a turn with a goal notice, as a user message would.
func (s *Server) acceptGoalNotice(ctx context.Context, cm *ConversationManager, service llm.Service, modelID, kind, text, display string) error {
	s.armGoal(cm)
	ctx = contextWithTurnUserData(ctx, goalNoticeUserData{GoalNotice: kind, Text: display})
	firstMessage, err := cm.AcceptUserMessage(ctx, service, modelID, llm.UserStringMessage(text))
	if err != nil {
		return err
	}
	if firstMessage {
		s.generateSlugAsync(cm.conversationID, display, modelID)
	}
	return nil
}

// sendGoalNotice gives the agent a goal notice for goal generation gen, if
// that goal is still active: a new turn when it is idle, or the running
// turn's next request.
func (s *Server) sendGoalNotice(ctx context.Context, cm *ConversationManager, generation int, kind, text, display string) {
	if g := cm.goal(); g == nil || g.Generation != generation || g.Status != db.GoalActive {
		return
	}
	s.armGoal(cm)
	cm.mu.Lock()
	modelID := cm.modelID
	cm.mu.Unlock()
	ctx = contextWithTurnUserData(ctx, goalNoticeUserData{GoalNotice: kind, Text: display})
	if err := cm.InjectMessage(ctx, modelID, llm.UserStringMessage(text)); err != nil {
		cm.logger.Error("Failed to send a goal notice", "kind", kind, "error", err)
	}
}

// recordGoalNotice records a goal notice that starts no turn, such as the
// goal being accepted or paused, and drops an idle loop so the next turn
// reads it from the log.
func (cm *ConversationManager) recordGoalNotice(ctx context.Context, kind, text, display string) {
	if err := cm.resetLoopAfter(false, func() error {
		if cm.IsAgentWorking() {
			return errAgentWorking
		}
		created, err := cm.db.CreateMessage(ctx, db.CreateMessageParams{
			ConversationID: cm.conversationID,
			Type:           db.MessageTypeUser,
			LLMData:        llm.UserStringMessage(text),
			UserData:       goalNoticeUserData{GoalNotice: kind, Text: display},
			UsageData:      llm.Usage{},
		})
		if err != nil {
			return err
		}
		return cm.publishCreated(ctx, *created)
	}); err != nil && !errors.Is(err, errAgentWorking) {
		cm.logger.Error("Failed to record a goal notice", "kind", kind, "error", err)
	}
}

// pauseGoalForStop pauses a live goal when the user presses Stop, so the
// stopped turn's end doesn't start another.
func (s *Server) pauseGoalForStop(ctx context.Context, conversationID string) {
	s.mu.Lock()
	cm := s.activeConversations[conversationID]
	s.mu.Unlock()
	if cm == nil {
		return
	}
	if g := cm.goal(); g.Live() {
		s.pauseGoal(ctx, cm, g.Generation, goalStoppedByYou)
	}
}

// pauseGoal pauses goal generation gen if it is still live, and reports
// whether it did.
func (s *Server) pauseGoal(ctx context.Context, cm *ConversationManager, generation int, reason string) bool {
	s.cancelGoalCheck(cm.conversationID)
	_, changed, err := cm.writeGoal(ctx, func(o *db.ConversationOptions) bool {
		if o.Goal == nil || o.Goal.Generation != generation || !o.Goal.Live() {
			return false
		}
		o.Goal.Status, o.Goal.Reason, o.Goal.Evidence, o.Goal.Waiting = db.GoalPaused, reason, "", ""
		return true
	})
	if err != nil {
		cm.logger.Error("Failed to pause the goal", "reason", reason, "error", err)
	}
	if changed {
		s.disarmGoal(cm.conversationID)
		// A turn end held back for the goal is announced now, as waiting on
		// the user unless the user stopped it (see takeOwedTurnEnd).
		s.announceSettledTurnEnds(cm.conversationID)
	}
	return changed
}

// goalStoppedByYou is the pause reason when the user pressed Stop.
const goalStoppedByYou = "stopped by you"

// pauseGoalAfterTurn pauses the goal at a turn end and tells the agent why.
// pauseGoal announces the turn end first: the notification quotes the
// agent's reply after the last user row, which the notice row would be.
func (s *Server) pauseGoalAfterTurn(ctx context.Context, cm *ConversationManager, generation int, reason string) {
	if s.pauseGoal(ctx, cm, generation, reason) {
		cm.recordGoalNotice(ctx, goalNoticePaused, "[Goal paused: "+reason+"] Wait for the user; the goal goes on only after /goal resume.",
			"Goal paused: "+reason+".")
	}
}

// pauseGoalsAfterRestart pauses goals that were live when Shelley stopped:
// a goal never resumes on its own.
func (s *Server) pauseGoalsAfterRestart(ctx context.Context) {
	paused, err := s.db.PauseLiveGoals(ctx, "Shelley restarted")
	if err != nil {
		s.logger.Error("Failed to pause goals after a restart", "error", err)
	}
	if len(paused) > 0 {
		s.logger.Info("Paused goals after a restart", "conversations", paused)
	}
}

// afterGoalTurn runs when a conversation goes idle, and when delegated work
// it may have waited on ends. With an active, armed goal it pauses the goal,
// checks a goal_done claim, or sends the agent back to work.
func (s *Server) afterGoalTurn(conversationID string) {
	ctx := context.Background()
	s.mu.Lock()
	cm := s.activeConversations[conversationID]
	s.mu.Unlock()
	if cm == nil || cm.role != roleTopLevel {
		return
	}
	if g := cm.goal(); g == nil || g.Status != db.GoalActive || !s.goalArmed(conversationID) {
		return
	}
	// A queued message goes first; the end of its turn is the one to check.
	<-cm.drainPendingMessages()
	if cm.IsAgentWorking() || cm.loopWillRunTurn() {
		return
	}
	g := cm.goal()
	if g == nil || g.Status != db.GoalActive {
		return
	}
	// Work the agent is waiting on wakes it again; check after that turn.
	// The goal says what it waits for, since that can take long, and with
	// a wait limit it stops waiting on that work once the limit passes.
	waiting, waitingIDs, err := s.goalWaitingOn(ctx, conversationID, g.WaitIgnored)
	if err != nil {
		cm.logger.Error("Failed to check delegated work for the goal", "error", err)
		return
	}
	expired := ""
	if waiting != "" {
		// Work the goal did not wait on before starts a wait of its own.
		newWork := slices.ContainsFunc(waitingIDs, func(id string) bool { return !slices.Contains(g.WaitingIDs, id) })
		if g.WaitLimit <= 0 || g.Waiting == "" || newWork || time.Since(g.WaitingSince) < goalWaitLimit(g) {
			s.setGoalWaiting(ctx, cm, waiting, waitingIDs)
			return
		}
		expired = waiting
	}
	if !s.takeGoalArm(conversationID) {
		return
	}
	checking := false
	defer func() {
		if !checking {
			s.endGoalStep(cm)
		}
	}()
	stop, err := s.goalTurnStop(ctx, conversationID)
	if err != nil {
		cm.logger.Error("Failed to read how the goal's turn ended", "error", err)
		return
	}
	if stop != "" {
		s.pauseGoalAfterTurn(ctx, cm, g.Generation, stop)
		return
	}
	reviewer := ""
	if modelID := s.backgroundModel(ctx); modelID != "" {
		reviewer = s.modelName(modelID)
	}
	opts, changed, err := cm.writeGoal(ctx, func(o *db.ConversationOptions) bool {
		if o.Goal == nil || o.Goal.Generation != g.Generation || o.Goal.Status != db.GoalActive {
			return false
		}
		o.Goal.Turns++
		o.Goal.Waiting = ""
		if expired != "" {
			o.Goal.WaitIgnored = append(o.Goal.WaitIgnored, waitingIDs...)
			o.Goal.WaitExpired = expired
		}
		if o.Goal.Evidence != "" {
			o.Goal.Status = db.GoalChecking
			o.Goal.ReviewerModel = reviewer
		}
		return true
	})
	if err != nil || !changed {
		if err != nil {
			cm.logger.Error("Failed to count the goal's turn", "error", err)
		}
		return
	}
	g = opts.Goal
	switch {
	case g.Status == db.GoalChecking:
		checking = true
		s.startGoalCheck(cm, *g)
	case g.Turns >= g.Limit:
		s.pauseGoalAfterTurn(ctx, cm, g.Generation, fmt.Sprintf("turn limit, %d turns", g.Limit))
	case expired != "":
		after := goalWaitMinutes(g)
		s.sendGoalNotice(ctx, cm, g.Generation, goalNoticeContinue,
			fmt.Sprintf("[Goal: turn %d of %d] The goal stopped waiting on %s, which still runs after %s; it keeps running. Continue toward the goal without waiting for it. Call goal_done with the evidence when it is fully met.", g.Turns+1, g.Limit, expired, after),
			fmt.Sprintf("Goal stopped waiting on %s after %s. Goal continues: turn %d of %d.", expired, after, g.Turns+1, g.Limit))
	default:
		s.sendGoalNotice(ctx, cm, g.Generation, goalNoticeContinue,
			fmt.Sprintf("[Goal: turn %d of %d] Continue toward the goal. Call goal_done with the evidence when it is fully met.", g.Turns+1, g.Limit),
			fmt.Sprintf("Goal continues: turn %d of %d.", g.Turns+1, g.Limit))
	}
}

func goalWaitLimit(g *db.Goal) time.Duration {
	return time.Duration(g.WaitLimit * float64(time.Minute))
}

// goalWaitMinutes is the goal's wait limit in words, such as "30 minutes".
func goalWaitMinutes(g *db.Goal) string {
	if g.WaitLimit == 1 {
		return "1 minute"
	}
	return strconv.FormatFloat(g.WaitLimit, 'f', -1, 64) + " minutes"
}

// recheckGoal runs afterGoalTurn for the top-level conversation above
// conversationID, whose delegated work may have ended without waking it.
func (s *Server) recheckGoal(conversationID string) {
	s.goalsMu.Lock()
	none := len(s.goals) == 0
	s.goalsMu.Unlock()
	if none {
		return
	}
	for seen := map[string]bool{}; !seen[conversationID]; {
		seen[conversationID] = true
		conv, err := s.db.GetConversationByID(context.Background(), conversationID)
		if err != nil || conv.ParentConversationID == nil {
			break
		}
		conversationID = *conv.ParentConversationID
	}
	if s.goalArmed(conversationID) {
		s.afterGoalTurn(conversationID)
	}
}

// goalWaitingOn names the delegated work conversationID waits on, or "",
// and the IDs of its jobs and subagents. It does not wait on the jobs and
// subagents in ignore.
func (s *Server) goalWaitingOn(ctx context.Context, conversationID string, ignore []string) (string, []string, error) {
	held, err := s.hasActiveDelegatedWork(ctx, conversationID)
	if err != nil || !held {
		return "", nil, err
	}
	var jobs []generated.BackgroundJob
	if err := s.db.Queries(ctx, func(q *generated.Queries) (err error) {
		jobs, err = q.ListRunningBackgroundJobs(ctx, conversationID)
		return err
	}); err != nil {
		return "", nil, err
	}
	children, err := s.db.GetSubagents(ctx, conversationID)
	if err != nil {
		return "", nil, err
	}
	// Only a subagent that works, or will, holds the goal.
	var holding []generated.Conversation
	for _, c := range children {
		if !isDelegatedSubagent(c) {
			continue
		}
		busy := c.AgentWorking
		if !busy {
			if busy, err = s.willWorkAgain(ctx, c.ConversationID); err != nil {
				return "", nil, err
			}
		}
		if busy {
			holding = append(holding, c)
		}
	}
	children = holding
	ignored := false
	jobs = slices.DeleteFunc(jobs, func(j generated.BackgroundJob) bool {
		skip := slices.Contains(ignore, j.JobID)
		ignored = ignored || skip
		return skip
	})
	children = slices.DeleteFunc(children, func(c generated.Conversation) bool {
		skip := slices.Contains(ignore, c.ConversationID)
		ignored = ignored || skip
		return skip
	})
	var ids []string
	for _, j := range jobs {
		ids = append(ids, j.JobID)
	}
	for _, c := range children {
		ids = append(ids, c.ConversationID)
	}
	what := goalWaitingWhat(jobs, children)
	if what == "delegated work" && ignored {
		return "", nil, nil // what holds it is work the goal stopped waiting on
	}
	return what, ids, nil
}

// goalWaitingWhat names the first of jobs, else of children, the work a
// goal waits on.
func goalWaitingWhat(jobs []generated.BackgroundJob, children []generated.Conversation) string {
	if len(jobs) > 0 {
		command := jobs[0].Command
		if line, _, cut := strings.Cut(command, "\n"); cut {
			command = line + " …"
		}
		if len(command) > 80 {
			command = command[:80] + "…"
		}
		if len(jobs) > 1 {
			return fmt.Sprintf("%d background jobs, the first: %s", len(jobs), command)
		}
		return "background job: " + command
	}
	slices.SortStableFunc(children, func(a, b generated.Conversation) int {
		switch {
		case a.AgentWorking == b.AgentWorking:
			return 0
		case a.AgentWorking:
			return -1
		}
		return 1
	})
	if len(children) > 0 && children[0].Slug != nil {
		return "subagent " + *children[0].Slug
	}
	return "delegated work"
}

// setGoalWaiting records what the active goal waits on. When it starts
// waiting, or starts waiting on work it did not wait on before, the wait
// limit starts again, and with a limit it checks the goal once that passes.
func (s *Server) setGoalWaiting(ctx context.Context, cm *ConversationManager, waiting string, ids []string) {
	started := false
	opts, _, err := cm.writeGoal(ctx, func(o *db.ConversationOptions) bool {
		if o.Goal == nil || o.Goal.Status != db.GoalActive || (o.Goal.Waiting == waiting && slices.Equal(o.Goal.WaitingIDs, ids)) {
			return false
		}
		newWork := slices.ContainsFunc(ids, func(id string) bool { return !slices.Contains(o.Goal.WaitingIDs, id) })
		if o.Goal.Waiting == "" || newWork {
			o.Goal.WaitingSince = time.Now()
			started = true
		}
		o.Goal.Waiting, o.Goal.WaitingIDs = waiting, ids
		return true
	})
	if err != nil {
		cm.logger.Error("Failed to record what the goal waits on", "error", err)
		return
	}
	if started && opts.Goal.WaitLimit > 0 {
		// A later wait or a new goal makes this a no-op: afterGoalTurn
		// reads the limit against the goal's own WaitingSince.
		time.AfterFunc(goalWaitLimit(opts.Goal), func() { s.afterGoalTurn(cm.conversationID) })
	}
}

// goalTurnStop returns why the turn that just ended should pause the goal,
// or "" if it shouldn't.
func (s *Server) goalTurnStop(ctx context.Context, conversationID string) (string, error) {
	typ, msg, err := s.db.LatestTurnEnd(ctx, conversationID)
	if err != nil {
		return "", err
	}
	if typ == db.MessageTypeError {
		switch msg.ErrorType {
		case llm.ErrorTypeTruncation:
			return "the reply hit the output limit three times in a row", nil
		case llm.ErrorTypeRefusal:
			return "the model refused to continue", nil
		default:
			return "the model request failed", nil
		}
	}
	text := strings.TrimSpace(lastTextContent(msg))
	last := text[strings.LastIndex(text, "\n")+1:]
	if need, ok := strings.CutPrefix(strings.TrimSpace(last), "BLOCKED:"); ok {
		return "blocked, waiting for you: " + strings.TrimSpace(need), nil
	}
	return "", nil
}

// startGoalCheck runs the verify command and the reviewer for goal g's
// claim in the background. /goal off, a new goal and Stop cancel it. It
// takes over the caller's goal step and ends it.
func (s *Server) startGoalCheck(cm *ConversationManager, g db.Goal) {
	ctx, cancel := context.WithCancel(context.Background())
	check := &goalCheck{cancel: cancel}
	s.goalsMu.Lock()
	run := s.goalRunLocked(cm.conversationID)
	if run.check != nil {
		run.check.cancel()
	}
	run.check = check
	s.goalsMu.Unlock()
	go func() {
		defer s.endGoalStep(cm)
		defer func() {
			cancel()
			s.goalsMu.Lock()
			if run := s.goals[cm.conversationID]; run != nil && run.check == check {
				run.check = nil
			}
			s.goalsMu.Unlock()
		}()
		s.checkGoal(ctx, cm, g)
	}()
}

func (s *Server) checkGoal(ctx context.Context, cm *ConversationManager, g db.Goal) {
	// finish applies the outcome only to the same goal, still checking.
	finish := func(modify func(*db.Goal)) bool {
		if ctx.Err() != nil {
			return false
		}
		_, changed, err := cm.writeGoal(context.Background(), func(o *db.ConversationOptions) bool {
			if o.Goal == nil || o.Goal.Generation != g.Generation || o.Goal.Status != db.GoalChecking {
				return false
			}
			o.Goal.Evidence, o.Goal.Waiting, o.Goal.ReviewerModel = "", "", ""
			modify(o.Goal)
			return true
		})
		if err != nil {
			cm.logger.Error("Failed to record the goal check", "error", err)
		}
		return changed
	}
	reject := func(text, display string) {
		if finish(func(goal *db.Goal) { goal.Status = db.GoalActive }) {
			s.sendGoalNotice(context.Background(), cm, g.Generation, goalNoticeRejected, "[Goal not accepted yet]\n"+text+"\n\nKeep working.", display)
		}
	}
	cm.mu.Lock()
	cwd, modelID := cm.cwd, cm.modelID
	reasoning := cm.conversationOptions.ThinkingLevel
	cm.mu.Unlock()
	modelID = s.goalReviewerModel(ctx, modelID)

	pause := func(reason string) {
		if finish(func(goal *db.Goal) { goal.Status, goal.Reason = db.GoalPaused, reason }) {
			s.announceSettledTurnEnds(cm.conversationID)
			cm.recordGoalNotice(context.Background(), goalNoticePaused, "[Goal paused: "+reason+"] Wait for the user; the goal goes on only after /goal resume.",
				"Goal paused: "+reason+".")
		}
	}

	if g.Verify != "" {
		// The verify command runs where the conversation works: a moved
		// conversation's cwd is a directory on its SSH host. A host that
		// can't be reached pauses the goal: another turn would not fix it.
		vm, _, _, err := s.conversationMachine(ctx, cm.conversationID, cwd)
		if err == nil && vm != nil {
			if err = vm.Prepare(ctx); err != nil {
				err = fmt.Errorf("could not reach %s: %w", vm.Name(), err)
			}
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			cm.logger.Error("Goal verify command could not start", "error", err)
			pause("the verify command could not start: " + err.Error())
			return
		}
		out, err := runGoalVerify(ctx, vm, cwd, g.Verify)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			reject(fmt.Sprintf("The verify command `%s` failed (%v). The end of its output:\n\n%s", g.Verify, err, out),
				fmt.Sprintf("Goal not accepted yet: the verify command failed (%v).", err))
			return
		}
	}
	verdict, err := s.reviewGoal(ctx, cm.conversationID, cwd, modelID, reasoning, g)
	if ctx.Err() != nil {
		return
	}
	switch {
	case err != nil:
		cm.logger.Error("Goal reviewer failed", "error", err)
		pause("the reviewer failed: " + err.Error())
	case goalAccepted(verdict):
		// goal_done goes with the goal: the notice drops an idle loop. Mid-turn
		// (the user wrote during the check) the tool stays until the loop is
		// next rebuilt and refuses calls.
		if finish(func(goal *db.Goal) { goal.Status = db.GoalDone }) {
			// The turn end first: its notification quotes the agent's reply
			// after the last user row, which the notice row would be.
			s.announceSettledTurnEnds(cm.conversationID)
			cm.recordGoalNotice(context.Background(), goalNoticeAccepted, "[Goal accepted] A reviewer with a fresh context confirmed the goal is met. The goal is done, and goal_done is gone.",
				"Goal accepted: the reviewer confirmed it is met.")
		}
	default:
		reject("A reviewer with a fresh context checked the work and did not accept it:\n\n"+capText(verdict),
			"Goal not accepted yet: the reviewer found it incomplete.")
	}
}

// reviewGoal runs a reviewer worker on goal g and returns its final reply.
func (s *Server) reviewGoal(ctx context.Context, parentID, cwd, modelID, reasoning string, g db.Goal) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, goalReviewTimeout)
	defer cancel()
	parent, err := s.db.GetConversationByID(ctx, parentID)
	if err != nil {
		return "", fmt.Errorf("load the conversation: %w", err)
	}
	tools := goalReviewerTools(db.ParseConversationOptions(parent.ConversationOptions))
	child, err := s.db.CreateGoalReviewer(ctx, parentID, cwd, modelID, reasoning, tools)
	if err != nil {
		return "", fmt.Errorf("create the reviewer: %w", err)
	}
	if _, err := NewSubagentRunner(s).RunSubagent(ctx, child.ConversationID, goalReviewPrompt(g, cwd), modelID, reasoning); err != nil {
		return "", err
	}
	manager, err := s.getOrCreateConversationManager(ctx, child.ConversationID, "")
	if err != nil {
		return "", err
	}
	select {
	case <-manager.idle():
	case <-ctx.Done():
		if err := manager.CancelConversation(context.Background()); err != nil {
			s.logger.Error("Failed to stop the goal reviewer", "conversationID", child.ConversationID, "error", err)
		}
		return "", ctx.Err()
	}
	messages, err := s.db.ListAgentMessagesSinceLastUser(ctx, child.ConversationID)
	if err != nil {
		return "", err
	}
	reply := finalResponseBody(messages)
	if strings.TrimSpace(reply) == "" {
		return "", errors.New("it gave no answer")
	}
	return reply, nil
}

// goalReviewerTools are a goal reviewer's tools: it runs checks and reads
// the work, without Shelley's edit tools, and gets no tool its conversation
// may not use.
func goalReviewerTools(parent db.ConversationOptions) map[string]string {
	tools := map[string]string{}
	for _, name := range []string{"bash", "read_code", "read_image"} {
		if claudetool.IsToolEnabled(name, parent.ToolOverrides, parent.DisableAllTools) {
			tools[name] = "on"
		}
	}
	return tools
}

// goalAccepted reports whether a reviewer's reply ends with VERDICT: DONE.
func goalAccepted(reply string) bool {
	reply = strings.TrimSpace(reply)
	last := reply[strings.LastIndex(reply, "\n")+1:]
	return strings.Trim(last, " \t*_") == "VERDICT: DONE"
}

// goalVerifyOnVM is the verify command on a VM, run by VMJobScript: the
// command (in $SHELLEY_GOAL_VERIFY) and then every process left in its group,
// as runGoalVerify does here, so no child holds the ssh session open.
const goalVerifyOnVM = `bash -c "$SHELLEY_GOAL_VERIFY"; s=$?; trap '' TERM; kill -TERM 0 2>/dev/null; exit $s`

// runGoalVerify runs the verify command in dir, on vm when it is not nil,
// and returns the end of its output. Its output goes to a file, so a
// background child that keeps it open does not hold up the result, and the
// command's process group is killed when it exits, so no child outlives the
// check.
func runGoalVerify(ctx context.Context, vm claudetool.VM, dir, command string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, goalVerifyTimeout)
	defer cancel()
	out, err := os.CreateTemp("", "shelley-goal-verify-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(out.Name())
	defer out.Close()
	cmd := exec.CommandContext(ctx, "bash", "-c", command)
	cmd.Dir = dir
	// On a VM the job lives while its stdin is open; closing it (or the ssh
	// process dying) kills the job there.
	var stdin io.Closer
	if vm != nil {
		argv := vm.Command(claudetool.VMJobScript, dir, goalVerifyOnVM, "SHELLEY_GOAL_VERIFY="+command)
		cmd = exec.CommandContext(ctx, argv[0], argv[1:]...)
		if stdin, err = cmd.StdinPipe(); err != nil {
			return "", err
		}
	}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if stdin != nil {
			stdin.Close()
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	err = cmd.Wait()
	if stdin != nil {
		stdin.Close()
	}
	syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("timed out after %s", goalVerifyTimeout)
	}
	return fileTail(out, goalTextCap), err
}

// fileTail returns about the last n bytes of f, marked when cut.
func fileTail(f *os.File, n int64) string {
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	start := max(info.Size()-n, 0)
	b := make([]byte, info.Size()-start)
	if _, err := f.ReadAt(b, start); err != nil && !errors.Is(err, io.EOF) {
		return ""
	}
	if start > 0 {
		return "[first part cut]\n" + string(b)
	}
	return string(b)
}

func goalStartText(objective, verify string) string {
	var b strings.Builder
	b.WriteString("[Goal set by the user]\n" + llm.GoalObjectivePrefix + objective + "\n")
	if verify != "" {
		b.WriteString("Verify command: " + verify + "\n")
	}
	b.WriteString("\nKeep working until the objective is fully met; you get a new turn after each one ends. When it is met, call goal_done with the evidence. Shelley then ")
	if verify != "" {
		b.WriteString("runs the verify command, and ")
	}
	b.WriteString(`a reviewer with a fresh context checks the work. If you are blocked on something only the user can do, end your reply with a line that starts with "BLOCKED:" and says what you need.`)
	return b.String()
}

func goalResumeText(objective string) string {
	return "[Goal resumed by the user]\n" + llm.GoalObjectivePrefix + objective +
		"\n\nContinue toward the objective. Call goal_done with the evidence when it is fully met, or end your reply with a line that starts with \"BLOCKED:\" if you need the user."
}

func goalReviewPrompt(g db.Goal, cwd string) string {
	check := "No verify command was set."
	if g.Verify != "" {
		check = fmt.Sprintf("The verify command `%s` passed.", g.Verify)
	}
	return llm.GoalReviewPrefix + " Another agent did the work and claims it is done; you did not see that work. Check it yourself in the working directory " + cwd +
		": read the code and run commands, but change nothing. Run every command in the foreground and wait for it, however long it takes.\n\nObjective:\n" + g.Objective +
		"\n\nThe agent's evidence:\n" + g.Evidence + "\n\n" + check +
		"\n\nGive your findings, then end your reply with one line: \"VERDICT: DONE\" if the objective is fully met, or \"VERDICT: NOT DONE\" with the reasons above it."
}

// goalStatusText answers a bare /goal.
func goalStatusText(g *db.Goal) string {
	if g == nil || g.Status == db.GoalOff {
		return "No goal is set. Send /goal followed by the objective to set one; add a last line \"verify: <command>\" to have Shelley run a check."
	}
	return "Goal: " + g.Objective + ". " + goalStatusLabel(g)
}

// goalStatusLabel is the status part of the goal line; the UI builds the
// same words (see ui/src/utils/goalStatus.ts).
func goalStatusLabel(g *db.Goal) string {
	switch g.Status {
	case db.GoalActive:
		return fmt.Sprintf("Active, turn %d of %d.", g.Turns+1, g.Limit)
	case db.GoalChecking:
		if g.ReviewerModel != "" {
			return "Checking the work on " + g.ReviewerModel + "."
		}
		return "Checking the work."
	case db.GoalPaused:
		return "Paused: " + g.Reason + ". Send /goal resume to continue."
	case db.GoalDone:
		return "Done: the reviewer accepted it."
	}
	return "Stopped."
}

func capText(s string) string {
	if len(s) <= goalTextCap {
		return s
	}
	return s[:goalTextCap] + "\n[cut at 4,000 characters]"
}
