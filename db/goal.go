package db

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"shelley.exe.dev/db/generated"
	"shelley.exe.dev/llm"
)

// Goal statuses. Active goals get a new turn after each turn ends; checking
// means the verify command or reviewer is running; paused waits for
// /goal resume; done and off are final.
const (
	GoalActive   = "active"
	GoalChecking = "checking"
	GoalPaused   = "paused"
	GoalDone     = "done"
	GoalOff      = "off"
)

// GoalReviewKind marks the worker that reviews a goal claim.
const GoalReviewKind = "goal-review"

// Goal is a conversation's /goal state (see ConversationOptions.Goal).
type Goal struct {
	Objective string `json:"objective"`
	Verify    string `json:"verify,omitempty"`
	Status    string `json:"status"`
	// Reason says why the goal is paused.
	Reason string `json:"reason,omitempty"`
	Turns  int    `json:"turns"`
	Limit  int    `json:"limit"`
	// Evidence is the agent's goal_done claim, checked after its turn ends.
	Evidence string `json:"evidence,omitempty"`
	// Waiting names the delegated work an active goal waits for before its
	// next step: a background job or a subagent. WaitingIDs are its job and
	// conversation IDs, and WaitingSince is when the goal started waiting on
	// the newest of them.
	Waiting      string    `json:"waiting,omitempty"`
	WaitingIDs   []string  `json:"waiting_ids,omitempty"`
	WaitingSince time.Time `json:"waiting_since,omitzero"`
	// WaitLimit is how many minutes the goal waits before it stops waiting
	// on that work, which it then ignores (WaitIgnored), and gives the agent
	// a turn; 0 waits for good. WaitExpired names the work it last stopped
	// waiting on.
	WaitLimit   float64  `json:"wait_limit_minutes,omitempty"`
	WaitIgnored []string `json:"wait_ignored,omitempty"`
	WaitExpired string   `json:"wait_expired,omitempty"`
	// ReviewerModel names the background model a check runs on. It is set
	// only while checking, and only when a background model is set.
	ReviewerModel string `json:"reviewer_model,omitempty"`
	// Generation counts /goal starts and resumes, so a check that finishes
	// after the goal was replaced or stopped changes nothing.
	Generation int `json:"generation"`
}

// Live reports whether the goal still has work: active or being checked.
func (g *Goal) Live() bool {
	return g != nil && (g.Status == GoalActive || g.Status == GoalChecking)
}

// CreateGoalReviewer creates the worker that reviews a goal claim in cwd,
// with only the tools named on in tools.
func (db *DB) CreateGoalReviewer(ctx context.Context, parentID, cwd, model, reasoning string, tools map[string]string) (*generated.Conversation, error) {
	conversationID, err := GenerateConversationID()
	if err != nil {
		return nil, fmt.Errorf("generate goal reviewer id: %w", err)
	}
	slug := "goal-review-" + strings.ToLower(conversationID)
	return db.createWorker(ctx, conversationID, slug, parentID, cwd, model, ConversationOptions{
		Kind:                 GoalReviewKind,
		ThinkingLevel:        reasoning,
		DisableNotifications: true,
		DisableAllTools:      true,
		ToolOverrides:        tools,
	})
}

// PauseLiveGoals pauses every active or checking goal with reason and
// returns the conversations it paused. Shelley runs it at startup: a goal
// never resumes on its own after a restart.
func (db *DB) PauseLiveGoals(ctx context.Context, reason string) ([]string, error) {
	var ids []string
	err := db.pool.Rx(ctx, func(ctx context.Context, rx *Rx) error {
		rows, err := rx.Conn().QueryContext(ctx, `
			SELECT conversation_id FROM conversations
			WHERE json_extract(conversation_options, '$.goal.status') IN (?, ?)`, GoalActive, GoalChecking)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	var paused []string
	for _, id := range ids {
		_, changed, err := db.ModifyConversationOptions(ctx, id, func(o *ConversationOptions) bool {
			if !o.Goal.Live() {
				return false
			}
			o.Goal.Status, o.Goal.Reason, o.Goal.Evidence = GoalPaused, reason, ""
			return true
		})
		if err != nil {
			return paused, fmt.Errorf("pause goal of %s: %w", id, err)
		}
		if changed {
			paused = append(paused, id)
		}
	}
	return paused, nil
}

// LatestTurnEnd returns the type and content of the conversation's newest
// agent or error row: how its last turn ended.
func (db *DB) LatestTurnEnd(ctx context.Context, conversationID string) (MessageType, llm.Message, error) {
	var typ string
	var raw *string
	err := db.pool.Rx(ctx, func(ctx context.Context, rx *Rx) error {
		return rx.Conn().QueryRowContext(ctx, `
			SELECT type, llm_data FROM messages
			WHERE conversation_id = ? AND type IN ('agent', 'error')
			ORDER BY sequence_id DESC LIMIT 1`, conversationID).Scan(&typ, &raw)
	})
	var msg llm.Message
	if err != nil {
		return "", msg, err
	}
	if raw != nil {
		if err := json.Unmarshal([]byte(*raw), &msg); err != nil {
			return "", msg, fmt.Errorf("decode the turn's last row: %w", err)
		}
	}
	return MessageType(typ), msg, nil
}
