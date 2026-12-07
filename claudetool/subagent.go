package claudetool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"shelley.exe.dev/llm"
)

// SubagentRunner is the interface for running a subagent conversation.
// This is implemented by the server package to avoid import cycles.
type SubagentRunner interface {
	// RunSubagent sends prompt to the subagent conversation and returns an
	// acknowledgement immediately. The subagent reports back with
	// message_parent.
	// modelID is the requested model; empty keeps an existing subagent's
	// model, or gives a new subagent the parent's.
	// reasoning is the user-facing reasoning/thinking level for the subagent
	// (one of "off", "minimal", "low", "medium", "high", "xhigh", "max");
	// an empty string means "use the service/conversation default".
	RunSubagent(ctx context.Context, conversationID, prompt, modelID, reasoning string) (string, error)
}

// subagentReasoningLevels are the user-facing reasoning/thinking levels a
// subagent may be given via the "reasoning" parameter.
var subagentReasoningLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// isValidReasoningLevel reports whether s is a recognized reasoning level.
func isValidReasoningLevel(s string) bool {
	for _, l := range subagentReasoningLevels {
		if s == l {
			return true
		}
	}
	return false
}

// AvailableModel describes a model that subagent and llm_one_shot can use.
type AvailableModel struct {
	Name string // Value the agent passes as the "model" parameter
	ID   string // Model ID to run; may name a specific route (e.g. "gpt-6-sol@sub")
}

// resolveModel maps the agent-facing model name to the model ID to run.
func resolveModel(available []AvailableModel, name string) (string, error) {
	var names []string
	for _, m := range available {
		if m.Name == name {
			return m.ID, nil
		}
		names = append(names, m.Name)
	}
	return "", fmt.Errorf("unknown model %q; available: %s", name, strings.Join(names, ", "))
}

// SubagentDB is the database interface for subagent operations.
// This is implemented by the db package.
type SubagentDB interface {
	// GetOrCreateSubagentConversation retrieves or creates a subagent conversation.
	// Returns the conversation ID and the actual slug used (may differ from requested
	// slug if a suffix was added for uniqueness).
	GetOrCreateSubagentConversation(ctx context.Context, slug, parentID, cwd string) (conversationID, actualSlug string, err error)
}

// SubagentInfo summarizes a delegated subagent conversation.
type SubagentInfo struct {
	Slug           string `json:"slug"`
	ConversationID string `json:"conversation_id"`
	Working        bool   `json:"working"`
	LastReply      string `json:"last_reply,omitempty"`
}

// SubagentController is an optional interface for listing and cancelling
// subagent conversations directly through the subagent tool.
type SubagentController interface {
	ListSubagents(ctx context.Context, parentConversationID string) ([]SubagentInfo, error)
	CancelSubagent(ctx context.Context, parentConversationID, slug string) (string, error)
}

// SubagentTool provides the ability to spawn and interact with subagent conversations.
type SubagentTool struct {
	DB                   SubagentDB
	ParentConversationID string
	WorkingDir           *MutableWorkingDir
	Runner               SubagentRunner
	Controller           SubagentController
	AvailableModels      []AvailableModel // Models the agent can choose from
	// ParentReasoning is the parent conversation's user-facing reasoning level
	// (one of "off", "minimal", "low", "medium", "high", "xhigh", "max",
	// or "" for the service default). Subagents inherit this when the "reasoning"
	// parameter is not specified.
	ParentReasoning string
	// DBPath is the Shelley database path (retained on ToolSetConfig).
	DBPath    string
	slugLocks sync.Map // map[string]*sync.Mutex
}

func (s *SubagentTool) lockSlug(slug string) func() {
	lockValue, _ := s.slugLocks.LoadOrStore(slug, &sync.Mutex{})
	lock := lockValue.(*sync.Mutex)
	lock.Lock()
	return lock.Unlock
}

const subagentName = "subagent"

func (s *SubagentTool) description() string {
	inspect := `To list your subagents and whether each is working:
shelley client subagents "$SHELLEY_CONVERSATION_ID"`
	if s.Controller != nil {
		inspect = `To list your subagents, whether each is working, and its latest reply, call
this tool with action "list". To stop a running subagent, call this tool with
action "cancel" and its slug.`
	}
	return `Delegate tasks to independent conversations, including parallel or
output-heavy work whose details should not fill your context.

Use a new slug to start a subagent; reuse its slug to continue that conversation.
A busy subagent receives the message during its current turn.

The tool returns immediately; the subagent works in the background and reports
back with messages. Its messages will wake you, so end your turn rather than
checking on subagents.

` + inspect + `

Subagents do not inherit your conversation. When writing prompts for subagents,
convey intent, nuance, and operational details — not just prescriptive instructions.
Explain how the task serves the user's broader goals, the rationale and constraints,
and what success looks like. Distinguish hard requirements from suggested approaches.
Give subagents enough context and autonomy to make good decisions and adapt as they learn.

Keep short context inline; put substantial context in reusable files, splitting
out shared material. Have subagents read primary sources directly.`
}

// subagentInputSchema builds the JSON schema, including model enum when models are available.
func (s *SubagentTool) subagentInputSchema() string {
	modelProp := ""
	if len(s.AvailableModels) > 0 {
		// Build the enum array
		var enumItems []string
		for _, m := range s.AvailableModels {
			enumItems = append(enumItems, fmt.Sprintf("%q", m.Name))
		}
		modelProp = fmt.Sprintf(`,
    "model": {
      "type": "string",
      "description": "Optional. LLM model for the subagent. Omit to keep an existing subagent's model, or to give a new subagent the parent conversation's model; set only when the user asks for a specific model.",
      "enum": [%s]
    }`, strings.Join(enumItems, ", "))
	}

	// reasoning is always available, regardless of the model catalog.
	var reasoningEnum []string
	for _, l := range subagentReasoningLevels {
		reasoningEnum = append(reasoningEnum, fmt.Sprintf("%q", l))
	}
	reasoningProp := fmt.Sprintf(`,
    "reasoning": {
      "type": "string",
      "description": "Reasoning/thinking effort level for the subagent. If omitted, the subagent inherits the parent conversation's reasoning level.",
      "enum": [%s]
    }`, strings.Join(reasoningEnum, ", "))

	actionProp := ""
	requiredClause := `
  "required": ["slug", "prompt"],`
	if s.Controller != nil {
		actionProp = `
    "action": {
      "type": "string",
      "description": "Action to perform (default: 'send'). Use 'list' to inspect subagents, 'cancel' to stop a running subagent by slug, or 'send' to start or message one.",
      "enum": ["send", "list", "cancel"]
    },`
		requiredClause = ""
	}

	return fmt.Sprintf(`{
  "type": "object",%s
  "properties": {%s
    "slug": {
      "type": "string",
      "description": "A short identifier for this subagent (e.g., 'research-api', 'test-runner')"
    },
    "prompt": {
      "type": "string",
      "description": "The message to send to the subagent. If it is still working, it receives the message during its current turn without being interrupted."
    }%s%s
  }
}`, requiredClause, actionProp, modelProp, reasoningProp)
}

type subagentInput struct {
	Action    string `json:"action,omitempty"`
	Slug      string `json:"slug,omitempty"`
	Prompt    string `json:"prompt,omitempty"`
	Model     string `json:"model,omitempty"`
	Reasoning string `json:"reasoning,omitempty"`
}

// Tool returns an llm.Tool for the subagent functionality.
func (s *SubagentTool) Tool() *llm.Tool {
	return &llm.Tool{
		Name:        subagentName,
		Description: s.description(),
		InputSchema: llm.MustSchema(s.subagentInputSchema()),
		Run:         llm.RunJSON(s.run),
	}
}

func (s *SubagentTool) run(ctx context.Context, req subagentInput) llm.ToolOut {
	action := req.Action
	if action == "" {
		action = "send"
	}
	switch action {
	case "list":
		return s.runList(ctx)
	case "cancel":
		return s.runCancel(ctx, req)
	case "send":
		return s.runSend(ctx, req)
	default:
		return llm.ErrorfToolOut("unknown action %q; expected send, list, or cancel", action)
	}
}

func (s *SubagentTool) runList(ctx context.Context) llm.ToolOut {
	if s.Controller == nil {
		return llm.ErrorfToolOut("subagent list is not available")
	}
	subs, err := s.Controller.ListSubagents(ctx, s.ParentConversationID)
	if err != nil {
		return llm.ErrorfToolOut("list subagents: %w", err)
	}
	if subs == nil {
		subs = []SubagentInfo{}
	}
	data, err := json.Marshal(subs)
	if err != nil {
		return llm.ErrorfToolOut("marshal subagents: %w", err)
	}
	return llm.ToolOut{LLMContent: llm.TextContent(string(data))}
}

func (s *SubagentTool) runCancel(ctx context.Context, req subagentInput) llm.ToolOut {
	if s.Controller == nil {
		return llm.ErrorfToolOut("subagent cancel is not available")
	}
	if req.Slug == "" {
		return llm.ErrorfToolOut("slug is required")
	}
	req.Slug = sanitizeSlug(req.Slug)
	if req.Slug == "" {
		return llm.ErrorfToolOut("slug must contain alphanumeric characters")
	}
	unlockSlug := s.lockSlug(req.Slug)
	defer unlockSlug()

	msg, err := s.Controller.CancelSubagent(ctx, s.ParentConversationID, req.Slug)
	if err != nil {
		return llm.ErrorfToolOut("cancel subagent %q: %w", req.Slug, err)
	}
	if msg == "" {
		msg = fmt.Sprintf("Cancelled subagent '%s'.", req.Slug)
	}
	return llm.ToolOut{
		LLMContent: llm.TextContent(msg),
		Display:    SubagentDisplayData{Slug: req.Slug},
	}
}

func (s *SubagentTool) runSend(ctx context.Context, req subagentInput) llm.ToolOut {
	// Validate slug
	if req.Slug == "" {
		return llm.ErrorfToolOut("slug is required")
	}
	req.Slug = sanitizeSlug(req.Slug)
	if req.Slug == "" {
		return llm.ErrorfToolOut("slug must contain alphanumeric characters")
	}

	if req.Prompt == "" {
		return llm.ErrorfToolOut("prompt is required")
	}

	unlockSlug := s.lockSlug(req.Slug)
	defer unlockSlug()

	// An omitted model is resolved by the runner: an existing subagent keeps
	// its own model, and a new one inherits the parent's.
	var modelID string
	if req.Model != "" {
		var err error
		if modelID, err = resolveModel(s.AvailableModels, req.Model); err != nil {
			return llm.ErrorToolOut(err)
		}
	}

	// Determine reasoning level: explicit choice > parent's reasoning level.
	reasoning := s.ParentReasoning
	if req.Reasoning != "" {
		if !isValidReasoningLevel(req.Reasoning) {
			return llm.ErrorfToolOut("unknown reasoning level %q; available: %s", req.Reasoning, strings.Join(subagentReasoningLevels, ", "))
		}
		reasoning = req.Reasoning
	}

	// Get or create the subagent conversation
	conversationID, actualSlug, err := s.DB.GetOrCreateSubagentConversation(ctx, req.Slug, s.ParentConversationID, s.WorkingDir.Get())
	if err != nil {
		return llm.ErrorfToolOut("failed to get/create subagent conversation: %w", err)
	}

	ack, err := s.Runner.RunSubagent(ctx, conversationID, req.Prompt, modelID, reasoning)
	if err != nil {
		return llm.ErrorfToolOut("subagent error: %w", err)
	}

	// Include actual slug in response if it differs from requested
	slugNote := ""
	if actualSlug != req.Slug {
		slugNote = fmt.Sprintf(" (Note: slug was changed to '%s' for uniqueness. Use '%s' for future messages to this subagent.)", actualSlug, actualSlug)
	}

	return llm.ToolOut{
		LLMContent: llm.TextContent(fmt.Sprintf("Subagent '%s':%s %s", actualSlug, slugNote, ack)),
		Display: SubagentDisplayData{
			Slug:           actualSlug,
			ConversationID: conversationID,
		},
	}
}

// SubagentDisplayData is the display data sent to the UI for subagent tool results.
type SubagentDisplayData struct {
	Slug           string `json:"slug"`
	ConversationID string `json:"conversation_id"`
}

func sanitizeSlug(slug string) string {
	// Lowercase, keep alphanumeric and hyphens
	var result strings.Builder
	for _, r := range strings.ToLower(slug) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			result.WriteRune(r)
		} else if r == ' ' || r == '_' {
			result.WriteRune('-')
		}
	}
	// Remove consecutive hyphens and trim
	s := result.String()
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	return strings.Trim(s, "-")
}
