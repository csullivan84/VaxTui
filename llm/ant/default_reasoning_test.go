package ant

import (
	"testing"

	"shelley.exe.dev/llm"
)

func TestDefaultReasoningLevel(t *testing.T) {
	tests := []struct {
		name  string
		level llm.ThinkingLevel
		want  string
	}{
		// Default and Off both send no thinking through applyAnthropicThinking,
		// so both must surface as "off" (the honest, model-visible behavior).
		{"default", llm.ThinkingLevelDefault, "off"},
		{"off", llm.ThinkingLevelOff, "off"},
		{"medium", llm.ThinkingLevelMedium, "medium"},
		{"high", llm.ThinkingLevelHigh, "high"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := &Service{Model: Claude48Opus, ThinkingLevel: tc.level}
			if got := s.DefaultReasoningLevel(); got != tc.want {
				t.Fatalf("DefaultReasoningLevel() = %q, want %q", got, tc.want)
			}
			// Must satisfy the llm.DefaultReasoner contract.
			if got := llm.ServiceDefaultReasoningLevel(s); got != tc.want {
				t.Fatalf("ServiceDefaultReasoningLevel() = %q, want %q", got, tc.want)
			}
		})
	}
}

// Haiku 5.5 and Sonnet 5 think when the thinking parameter is omitted, so an
// explicit off must send {"type":"disabled"}. Models without a toggle reject
// that with a 400 (verified live), so they keep omitting it or clamping.
func TestExplicitOffDisablesDefaultThinking(t *testing.T) {
	for _, tc := range []struct {
		name, model string
		level       llm.ThinkingLevel
		want        string // thinking.type, "" for omitted
	}{
		{"haiku 5.5 off", Claude55Haiku, llm.ThinkingLevelOff, "disabled"},
		{"sonnet 5 off", Claude5Sonnet, llm.ThinkingLevelOff, "disabled"},
		{"haiku 5.5 default stays omitted", Claude55Haiku, llm.ThinkingLevelDefault, ""},
		{"opus 5.5 off clamps to adaptive", Claude55Opus, llm.ThinkingLevelOff, "adaptive"},
		{"legacy budget off stays omitted", Claude45Sonnet, llm.ThinkingLevelOff, ""},
		{"unknown adaptive off stays omitted", "claude-opus-9", llm.ThinkingLevelOff, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Service{Model: tc.model}
			got := s.fromLLMRequest(&llm.Request{
				ThinkingLevel: tc.level,
				ToolChoice:    &llm.ToolChoice{Type: llm.ToolChoiceTypeTool, Name: "bash"},
			})
			gotType := ""
			if got.Thinking != nil {
				gotType = got.Thinking.Type
			}
			if gotType != tc.want {
				t.Fatalf("thinking = %+v, want type %q", got.Thinking, tc.want)
			}
			if gotType == "disabled" {
				if *got.Thinking != (thinking{Type: "disabled"}) || got.OutputConfig != nil {
					t.Fatalf("disabled thinking carries extra fields: %+v, output_config %+v", got.Thinking, got.OutputConfig)
				}
				if got.ToolChoice == nil {
					t.Fatal("disabled thinking dropped the forced tool choice")
				}
			}
		})
	}
}
