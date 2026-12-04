package server

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"shelley.exe.dev/db"
	"shelley.exe.dev/db/generated"
	"shelley.exe.dev/llm"
	"shelley.exe.dev/llm/llmhttp"
)

//go:embed next_prompt_suggestion_prompt.txt
var nextPromptSuggestionPrompt string

const (
	nextPromptSuggestionPurpose  = "next_prompt_suggestion"
	nextPromptSuggestionMaxRunes = 240
	nextPromptQuickRepliesMax    = 4
	nextPromptQuickReplyMaxRunes = 24
)

// scheduleNextPromptSuggestion asks the model, in the background, what the
// user will type after the top-level turn that ended at endSeq, unless
// something else is already going on. Activity cancels it (see
// cancelSuggestionLocked).
func (cm *ConversationManager) scheduleNextPromptSuggestion(endSeq int64) {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.cancelSuggestionLocked()
	if cm.role != roleTopLevel || cm.agentWorking || cm.cancelling || cm.loopTearingDown || cm.startingGeneration || cm.distilling {
		return
	}
	cm.suggestNextPromptLocked(endSeq)
}

// cancelSuggestionLocked stops the next prompt suggestion in flight, if
// any. Activity, settings changes and archiving all go through here. The
// caller holds mu.
func (cm *ConversationManager) cancelSuggestionLocked() {
	if cm.cancelSuggestion != nil {
		cm.cancelSuggestion()
		cm.cancelSuggestion = nil
	}
}

// cancelBackgroundWork stops the work a turn's end started in the
// background: the next prompt suggestion and the chapter index.
func (cm *ConversationManager) cancelBackgroundWork() {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.cancelSuggestionLocked()
	cm.cancelChapterIndexLocked()
}

// suggestNextPromptLocked starts the suggestion request for the turn that
// ended at endSeq. The request is the next turn's would-be prefix, the
// turn's last request and what followed it, plus the suggestion prompt, so
// the provider's prompt cache covers nearly all of it. The caller holds mu.
func (cm *ConversationManager) suggestNextPromptLocked(endSeq int64) {
	tail := cm.lastRequestTail
	// Providers reject empty messages, and an empty reply leaves nothing to
	// follow up on anyway.
	if cm.lastRequest == nil || len(tail) == 0 || slices.ContainsFunc(tail, func(m llm.Message) bool { return len(m.Content) == 0 }) {
		return
	}
	req := *cm.lastRequest
	req.Messages = slices.Concat(req.Messages, tail, []llm.Message{llm.UserStringMessage(nextPromptSuggestionPrompt)})
	service := cm.lastRequestService
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	cm.cancelSuggestion = cancel
	go func() {
		defer cancel()
		if err := cm.suggestNextPrompt(ctx, endSeq, service, &req); err != nil && !errors.Is(ctx.Err(), context.Canceled) {
			cm.logger.Warn("next prompt suggestion failed", "error", err)
		}
	}()
}

func (cm *ConversationManager) suggestNextPrompt(ctx context.Context, endSeq int64, service llm.Service, req *llm.Request) error {
	s := cm.server
	if on, err := s.flagOn(ctx, FlagNextPromptSuggestions); err != nil || !on {
		return err
	}
	// Spend nothing on a suggestion the composer will not show: the user
	// answers channel conversations in their chat, and other work will start
	// another turn first.
	conversation, err := s.db.GetConversationByID(ctx, cm.conversationID)
	if err != nil || conversation.ExternalConversationID != nil {
		return err
	}
	if quiet, err := s.conversationQuiet(ctx, conversation); err != nil || !quiet {
		return err
	}
	ctx = llmhttp.WithConversationID(llm.WithPurpose(ctx, nextPromptSuggestionPurpose), cm.conversationID)
	resp, err := service.Do(ctx, req)
	if err != nil {
		return err
	}
	text, quickReplies, err := parseNextPromptSuggestion(resp)
	if err != nil {
		cm.logger.Warn("unusable next prompt suggestion", "error", err)
	}
	// Record what was spent even if the conversation moved on meanwhile.
	usage := llm.PurposedUsage{Purpose: nextPromptSuggestionPurpose, Usage: resp.UsageWithMeta()}
	marker, err := s.db.SetNextPromptSuggestion(context.WithoutCancel(ctx), cm.conversationID, endSeq, text, quickReplies, usage)
	if err != nil {
		return err
	}
	s.notifySubscribers(context.WithoutCancel(ctx), cm.conversationID, *marker)
	return nil
}

// parseNextPromptSuggestion returns the suggested message, or "" when the
// model had none, and its quick replies. A reply that breaks the requested
// format is an error. So is an unusable suggestion, but then the quick
// replies are still returned. They are kept up to the first unusable one,
// and at most four.
func parseNextPromptSuggestion(resp *llm.Response) (string, []string, error) {
	var reply struct {
		Suggestion   *string         `json:"suggestion"`
		QuickReplies json.RawMessage `json:"quick_replies"`
	}
	if err := json.Unmarshal([]byte(llm.FirstText(resp)), &reply); err != nil {
		types := make([]string, len(resp.Content))
		for i, c := range resp.Content {
			types[i] = c.Type.String()
		}
		return "", nil, fmt.Errorf("decode %q (stop reason %v, content %v): %w", llm.FirstText(resp), resp.StopReason, types, err)
	}
	// A malformed list costs only the quick replies, not the suggestion.
	var items []any
	_ = json.Unmarshal(reply.QuickReplies, &items)
	var quickReplies []string
	for _, r := range items {
		if len(quickReplies) == nextPromptQuickRepliesMax {
			break
		}
		text, _ := r.(string)
		text = strings.TrimSpace(text)
		// A tap sends the reply as typed, so it must not run a command.
		if text == "" || !oneLine(text, nextPromptQuickReplyMaxRunes) || strings.ContainsAny(text[:1], "/!") {
			break
		}
		if !slices.ContainsFunc(quickReplies, func(q string) bool { return strings.EqualFold(q, text) }) {
			quickReplies = append(quickReplies, text)
		}
	}
	if reply.Suggestion == nil {
		return "", quickReplies, nil
	}
	text := strings.TrimSpace(*reply.Suggestion)
	if !oneLine(text, nextPromptSuggestionMaxRunes) {
		return "", quickReplies, fmt.Errorf("not one line of at most %d characters: %q", nextPromptSuggestionMaxRunes, text)
	}
	return text, quickReplies, nil
}

// oneLine reports whether text is one line of at most maxRunes characters.
func oneLine(text string, maxRunes int) bool {
	lineBreak := func(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Zl, unicode.Zp) }
	return utf8.RuneCountInString(text) <= maxRunes && !strings.ContainsFunc(text, lineBreak)
}

// conversationQuiet reports whether nothing is going on in conversation
// besides waiting for the user: it is not archived, a draft, interrupted, or
// working, and has no queued or delegated work.
func (s *Server) conversationQuiet(ctx context.Context, conversation *generated.Conversation) (bool, error) {
	if conversation.Archived || conversation.IsDraft || conversation.TurnInterrupted || conversation.AgentWorking ||
		len(db.ParseQueuedMessages(conversation.QueuedMessages)) > 0 {
		return false, nil
	}
	delegated, err := s.hasActiveDelegatedWork(ctx, conversation.ConversationID)
	return !delegated, err
}
