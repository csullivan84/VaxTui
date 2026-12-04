package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"shelley.exe.dev/db"
	"shelley.exe.dev/db/generated"
	"shelley.exe.dev/featureflags"
	"shelley.exe.dev/llm"
	"shelley.exe.dev/llm/llmhttp"
)

// /check is a second reader: one model request, with no tools, that
// compares the figures in the conversation's last answer with the tool
// output the answer came from. Its reply is recorded as a check row, which
// the agent never sees.

// FlagCheckCommand offers /check.
var FlagCheckCommand = featureflags.Register(featureflags.Flag{
	Name:        "check-command",
	Description: "Offer /check: a second reader compares the figures in the last answer with the tool output behind it. Each /check costs one model request on the conversation's model.",
	Default:     false,
})

const (
	checkCommand    = "/check"
	checkTimeout    = 5 * time.Minute
	checkToolOutCap = 60000
)

// checkUserData marks a check row; Failed says the check could not run.
type checkUserData struct {
	Failed bool `json:"failed,omitempty"`
}

// handleCheckCommand runs /check and writes the reply: the id of the check
// row it will record. It reports false for other messages.
func (s *Server) handleCheckCommand(ctx context.Context, w http.ResponseWriter, manager *ConversationManager, service llm.Service, message string) bool {
	if strings.TrimSpace(message) != checkCommand {
		return false
	}
	on, err := s.flagOn(ctx, FlagCheckCommand)
	if err != nil {
		s.internalError(w, "Failed to read the check-command flag", err, "conversationID", manager.conversationID)
		return true
	}
	if !on {
		http.Error(w, "Turn on check-command in Feature flags to use /check.", http.StatusConflict)
		return true
	}
	if manager.IsAgentWorking() {
		http.Error(w, "Finish or stop the current turn first, then send /check again.", http.StatusConflict)
		return true
	}
	messages, err := s.db.ListMessagesForContext(ctx, manager.conversationID)
	if err != nil {
		s.internalError(w, "Failed to read the conversation", err, "conversationID", manager.conversationID)
		return true
	}
	answer, toolOutput := checkInput(messages)
	if answer == "" {
		http.Error(w, "There is no answer to check yet.", http.StatusConflict)
		return true
	}
	if !manager.checkRunning.CompareAndSwap(false, true) {
		http.Error(w, "A check is already running.", http.StatusConflict)
		return true
	}
	id := uuid.New().String()
	go func() {
		defer manager.checkRunning.Store(false)
		s.runCheck(context.WithoutCancel(ctx), manager, service, id, checkPrompt(answer, toolOutput))
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "check-command", "message_id": id})
	return true
}

// runCheck makes the check request and records its reply, or its failure,
// as row id. Only the request is timed: a request that ran out of time is
// still recorded.
func (s *Server) runCheck(ctx context.Context, cm *ConversationManager, service llm.Service, id, prompt string) {
	requestCtx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	requestCtx = llmhttp.WithConversationID(llm.WithPurpose(requestCtx, "check"), cm.conversationID)
	response, err := service.Do(requestCtx, &llm.Request{Messages: []llm.Message{llm.UserStringMessage(prompt)}})
	ctx = context.WithoutCancel(ctx)
	text, data := "", checkUserData{}
	var usage []llm.PurposedUsage
	if err != nil {
		text, data.Failed = "Check failed: "+err.Error(), true
	} else {
		text = strings.TrimSpace(llm.FirstText(response))
		usage = []llm.PurposedUsage{{Purpose: "check", Usage: response.UsageWithMeta()}}
		if !strings.HasPrefix(text, "Check:") {
			text = "Check: " + text
		}
	}
	created, err := s.db.CreateMessage(ctx, db.CreateMessageParams{
		ConversationID:      cm.conversationID,
		MessageID:           id,
		Type:                db.MessageTypeCheck,
		LLMData:             llm.Message{Role: llm.MessageRoleAssistant, Content: []llm.Content{{Type: llm.ContentTypeText, Text: text}}},
		UserData:            data,
		UsageData:           llm.Usage{},
		OtherUsageData:      usage,
		ExcludedFromContext: true,
	})
	if err != nil {
		cm.logger.Error("Failed to record a check", "error", err)
		return
	}
	if err := cm.publishCreated(ctx, *created); err != nil {
		cm.logger.Error("Failed to publish a check", "error", err)
	}
}

// checkInput returns the text of the conversation's last answer (its last
// end-of-turn reply) and the tool output since the user message it answers,
// the newest kept when it is long.
func checkInput(messages []generated.Message) (answer, toolOutput string) {
	i := len(messages) - 1
	for ; i >= 0 && answer == ""; i-- {
		if m, ok := decodeLLM(messages[i]); ok && messages[i].Type == string(db.MessageTypeAgent) && m.EndOfTurn {
			answer = strings.TrimSpace(lastTextContent(m))
		}
	}
	var outputs []string
	size := 0
	for ; i >= 0; i-- {
		m, ok := decodeLLM(messages[i])
		if !ok || m.Role != llm.MessageRoleUser {
			continue
		}
		results := 0
		for _, c := range m.Content {
			for _, r := range c.ToolResult {
				if r.Text != "" && size < checkToolOutCap {
					outputs = append(outputs, r.Text)
					size += len(r.Text)
				}
				results++
			}
		}
		if results == 0 && lastTextContent(m) != "" {
			break // the user message the answer answers
		}
	}
	slices.Reverse(outputs)
	toolOutput = strings.Join(outputs, "\n---\n")
	if len(toolOutput) > checkToolOutCap {
		toolOutput = "[earlier output cut]\n" + toolOutput[len(toolOutput)-checkToolOutCap:]
	}
	return answer, toolOutput
}

func decodeLLM(m generated.Message) (llm.Message, bool) {
	var msg llm.Message
	if m.LlmData == nil || json.Unmarshal([]byte(*m.LlmData), &msg) != nil {
		return msg, false
	}
	return msg, true
}

// checkFigure matches a figure: digits, with an optional currency sign,
// separators, decimals and percent sign.
var checkFigure = regexp.MustCompile(`[$£€]?\d+(?:[.,]\d+)*%?`)

// checkPrompt asks for the check, naming the answer's figures that appear
// nowhere in the tool output.
func checkPrompt(answer, toolOutput string) string {
	var missing []string
	for _, f := range checkFigure.FindAllString(answer, -1) {
		if !strings.Contains(toolOutput, f) && !slices.Contains(missing, f) {
			missing = append(missing, f)
		}
	}
	notFound := "none"
	if len(missing) > 0 {
		notFound = strings.Join(missing, ", ")
	}
	if toolOutput == "" {
		toolOutput = "(no tool output)"
	}
	return fmt.Sprintf(`%s Check every figure, name and claim in the answer below against the tool output it came from. Use only the tool output; you have no tools.

Start with one line "Check: ..." that sums it up for a screen reader, such as "Check: all 3 figures match." or "Check: 2 figures differ.", then one short line per problem, quoting the answer and the tool output exactly.

Figures in the answer found nowhere in the tool output: %s

<answer>
%s
</answer>

<tool_output>
%s
</tool_output>`, llm.CheckPrefix, notFound, answer, toolOutput)
}
