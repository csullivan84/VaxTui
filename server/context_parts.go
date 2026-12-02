package server

import (
	"net/http"
	"strconv"
)

// contextPart is one share of the last model request's prompt.
type contextPart struct {
	Label  string `json:"label"`
	Tokens uint64 `json:"tokens"`
}

// contextPartsResponse splits the last model request's prompt. Total is the
// input tokens the provider counted. The system prompt and tool definitions
// are estimated from their size (about four bytes a token); the conversation
// is the rest. Parts is empty when no request has finished since the
// conversation's loop started.
type contextPartsResponse struct {
	Total uint64        `json:"total"`
	Parts []contextPart `json:"parts"`
}

func (s *Server) handleContextParts(w http.ResponseWriter, r *http.Request, conversationID string) {
	resp := contextPartsResponse{Parts: []contextPart{}}
	s.mu.Lock()
	manager := s.activeConversations[conversationID]
	s.mu.Unlock()
	if manager != nil {
		manager.mu.Lock()
		loopInstance := manager.loop
		manager.mu.Unlock()
		if loopInstance != nil {
			if parts, ok := loopInstance.ContextParts(); ok {
				resp = splitContext(parts.InputTokens, uint64(parts.SystemBytes/4), uint64(parts.ToolBytes/4), parts.Tools)
			}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// splitContext names the parts of a prompt of total tokens whose system
// prompt and tool definitions take about system and tools tokens.
func splitContext(total, system, tools uint64, toolCount int) contextPartsResponse {
	if system > total {
		system = total
	}
	if tools > total-system {
		tools = total - system
	}
	return contextPartsResponse{Total: total, Parts: []contextPart{
		{Label: "System prompt (instructions, AGENTS.md, skills)", Tokens: system},
		{Label: "Tool definitions (" + pluralTools(toolCount) + ")", Tokens: tools},
		{Label: "Conversation", Tokens: total - system - tools},
	}}
}

func pluralTools(n int) string {
	if n == 1 {
		return "1 tool"
	}
	return strconv.Itoa(n) + " tools"
}
