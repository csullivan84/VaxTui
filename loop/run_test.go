package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"shelley.exe.dev/llm"
)

type runTestService struct {
	requests []*llm.Request
	first    []llm.Content
	response *llm.Response
	failure  error
	// script, if set, answers request i with script[i], repeating its last
	// response once it runs out.
	script []*llm.Response
}

func TestRunDynamicToolEndTurn(t *testing.T) {
	for _, tc := range []struct {
		name       string
		endTurn    bool
		wantRounds int
	}{
		{name: "final report", endTurn: true, wantRounds: 1},
		{name: "progress report", endTurn: false, wantRounds: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &runTestService{}
			var recorded []llm.Message
			record := func(_ context.Context, m llm.Message) error {
				recorded = append(recorded, m)
				return nil
			}
			err := Run(t.Context(), RunConfig{
				LLM:      service,
				Messages: []llm.Message{llm.UserStringMessage("start")},
				Tools: []*llm.Tool{{Name: "work", Run: func(context.Context, json.RawMessage) llm.ToolOut {
					return llm.ToolOut{LLMContent: llm.TextContent("reported"), EndTurn: tc.endTurn}
				}}},
				Hooks: Hooks{
					OnResponse: func(_ context.Context, response Response) error {
						return record(t.Context(), response.Message)
					},
					OnToolResponse: func(_ context.Context, response ToolResponse) error {
						return record(t.Context(), response.Message)
					},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := len(service.requests); got != tc.wantRounds {
				t.Fatalf("model rounds = %d, want %d", got, tc.wantRounds)
			}
			if len(recorded) != 3 {
				t.Fatalf("recorded %d messages, want tool use, result, and terminal message", len(recorded))
			}
			last := recorded[len(recorded)-1]
			if !last.EndOfTurn || last.ExcludedFromContext != tc.endTurn {
				t.Fatalf("last message = %+v, want terminal marker only for final report", last)
			}
			if tc.endTurn && len(last.Content) != 0 {
				t.Fatalf("terminal marker should be invisible: %+v", last)
			}
		})
	}
}

func TestRunToolEndTurnRequiresPersistedMarker(t *testing.T) {
	service := &runTestService{}
	err := Run(t.Context(), RunConfig{
		LLM:      service,
		Messages: []llm.Message{llm.UserStringMessage("start")},
		Tools: []*llm.Tool{{Name: "work", Run: func(context.Context, json.RawMessage) llm.ToolOut {
			return llm.ToolOut{EndTurn: true}
		}}},
		Hooks: Hooks{OnResponse: func(_ context.Context, response Response) error {
			if response.Message.EndOfTurn {
				return errors.New("marker storage failed")
			}
			return nil
		}},
	})
	if !errors.Is(err, errMessagePersistence) {
		t.Fatalf("marker failure = %v, want message persistence failure", err)
	}
	if len(service.requests) != 1 {
		t.Fatalf("sent %d model requests despite terminal marker failure", len(service.requests))
	}
}

func TestRunConditionalTurnEndingToolMustBeCalledAlone(t *testing.T) {
	service := &runTestService{first: []llm.Content{
		{Type: llm.ContentTypeToolUse, ID: "final", ToolName: "report", ToolInput: json.RawMessage(`{"end_turn":true}`)},
		{Type: llm.ContentTypeToolUse, ID: "sibling", ToolName: "work", ToolInput: json.RawMessage(`{}`)},
	}}
	reported, worked := false, false
	err := Run(t.Context(), RunConfig{
		LLM:      service,
		Messages: []llm.Message{llm.UserStringMessage("start")},
		Tools: []*llm.Tool{
			{Name: "report", EndsTurnWhen: func(input json.RawMessage) bool {
				var req struct {
					EndTurn bool `json:"end_turn"`
				}
				return json.Unmarshal(input, &req) == nil && req.EndTurn
			}, Run: func(context.Context, json.RawMessage) llm.ToolOut {
				reported = true
				return llm.ToolOut{EndTurn: true}
			}},
			{Name: "work", Run: func(context.Context, json.RawMessage) llm.ToolOut {
				worked = true
				return llm.ToolOut{}
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if reported || !worked {
		t.Fatalf("final report ran with siblings: reported=%v worked=%v", reported, worked)
	}
	if len(service.requests) != 2 {
		t.Fatalf("model requests=%d, want error result followed by another round", len(service.requests))
	}
	result := service.requests[1].Messages[2]
	if !result.Content[0].ToolError || !strings.Contains(result.Content[0].ToolResult[0].Text, "called alone") {
		t.Fatalf("final report did not receive a solo-call error: %+v", result)
	}
}

func (s *runTestService) Do(_ context.Context, req *llm.Request) (*llm.Response, error) {
	s.requests = append(s.requests, req)
	if len(s.script) > 0 {
		return s.script[min(len(s.requests), len(s.script))-1], nil
	}
	if len(s.requests) == 1 {
		if s.response != nil || s.failure != nil {
			return s.response, s.failure
		}
		content := s.first
		if content == nil {
			content = []llm.Content{{Type: llm.ContentTypeToolUse, ID: "job", ToolName: "work", ToolInput: json.RawMessage(`{}`)}}
		}
		return &llm.Response{Role: llm.MessageRoleAssistant, StopReason: llm.StopReasonToolUse, Content: content}, nil
	}
	return &llm.Response{Role: llm.MessageRoleAssistant, StopReason: llm.StopReasonEndTurn, Content: llm.TextContent("done")}, nil
}

func (*runTestService) Provider() string       { return "test" }
func (*runTestService) MaxImageDimension() int { return 0 }
func (*runTestService) MaxImageBytes() int     { return 0 }
func (*runTestService) SupportsImages() bool   { return false }

func TestRunDrainsPendingBetweenModelRequests(t *testing.T) {
	service := &runTestService{}
	var recorded []llm.Message
	checks := 0
	err := Run(t.Context(), RunConfig{
		LLM:      service,
		Messages: []llm.Message{{Role: llm.MessageRoleUser, Content: llm.TextContent("start")}},
		Tools: []*llm.Tool{{Name: "work", InputSchema: json.RawMessage(`{"type":"object","properties":{}}`), Run: func(context.Context, json.RawMessage) llm.ToolOut {
			return llm.ToolOut{LLMContent: llm.TextContent("finished")}
		}}},
		Pending: func(_ context.Context, messages []llm.Message) ([]llm.Message, error) {
			checks++
			if checks == 2 {
				return append(messages, llm.Message{Role: llm.MessageRoleUser, Content: llm.TextContent("child completed")}), nil
			}
			return messages, nil
		},
		Hooks: Hooks{
			OnResponse: func(_ context.Context, response Response) error {
				recorded = append(recorded, response.Message)
				return nil
			},
			OnToolResponse: func(_ context.Context, response ToolResponse) error {
				recorded = append(recorded, response.Message)
				return nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if checks != 2 || len(service.requests) != 2 {
		t.Fatalf("pending checks = %d, requests = %d; want two of each", checks, len(service.requests))
	}
	messages := service.requests[1].Messages
	if len(messages) != 4 || messages[2].Content[0].ToolUseID != "job" || messages[3].Content[0].Text != "child completed" {
		t.Fatalf("second request lost tool-result / pending order: %+v", messages)
	}
	if len(recorded) != 3 || recorded[0].Role != llm.MessageRoleAssistant || recorded[1].Content[0].ToolUseID != "job" || recorded[2].Content[0].Text != "done" {
		t.Fatalf("persisted responses out of order: %+v", recorded)
	}
}

func TestRunSkipsQueuedCallAfterCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		started := make(chan string, 2)
		tool := &llm.Tool{
			Name: "browser",
			Run: func(ctx context.Context, input json.RawMessage) llm.ToolOut {
				var request struct{ Name string }
				if err := json.Unmarshal(input, &request); err != nil {
					return llm.ErrorToolOut(err)
				}
				started <- request.Name
				if request.Name == "navigate" {
					<-ctx.Done()
					return llm.ErrorToolOut(ctx.Err())
				}
				return llm.ErrorfToolOut("queued sequential call ran after cancellation")
			},
		}
		service := &runTestService{first: []llm.Content{
			{Type: llm.ContentTypeToolUse, ID: "navigate", ToolName: tool.Name, ToolInput: json.RawMessage(`{"name":"navigate"}`)},
			{Type: llm.ContentTypeToolUse, ID: "screenshot", ToolName: tool.Name, ToolInput: json.RawMessage(`{"name":"screenshot"}`)},
		}}
		var recorded llm.Message
		done := make(chan error, 1)
		go func() {
			done <- Run(ctx, RunConfig{
				LLM: service, Messages: []llm.Message{llm.UserStringMessage("work")}, Tools: []*llm.Tool{tool},
				Hooks: Hooks{OnToolResponse: func(_ context.Context, response ToolResponse) error {
					recorded = response.Message
					return nil
				}},
			})
		}()
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error = %v, want cancellation", err)
		}
		if len(started) != 1 || <-started != "navigate" {
			t.Error("queued sequential call ran after cancellation")
		}
		if len(service.requests) != 1 {
			t.Errorf("model requests = %d, want 1", len(service.requests))
		}
		if len(recorded.Content) != 2 || recorded.Content[0].ToolUseID != "navigate" || recorded.Content[1].ToolUseID != "screenshot" || recorded.Content[1].ToolResult[0].Text != notExecutedToolResultText {
			t.Fatalf("tool results = %+v, want ordered results with screenshot not executed", recorded.Content)
		}
	})
}

type cancellingRunService struct{ entered chan struct{} }

func (s *cancellingRunService) Do(ctx context.Context, _ *llm.Request) (*llm.Response, error) {
	close(s.entered)
	<-ctx.Done()
	return nil, ctx.Err()
}
func (*cancellingRunService) Provider() string       { return "test" }
func (*cancellingRunService) MaxImageDimension() int { return 0 }
func (*cancellingRunService) MaxImageBytes() int     { return 0 }
func (*cancellingRunService) SupportsImages() bool   { return false }

func TestRunCancellationDoesNotPublishModelFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service := &cancellingRunService{entered: make(chan struct{})}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var recorded []llm.Message
		done := make(chan error, 1)
		go func() {
			done <- Run(ctx, RunConfig{
				LLM: service, Messages: []llm.Message{{Role: llm.MessageRoleUser, Content: llm.TextContent("hello")}},
				Hooks: Hooks{OnResponse: func(_ context.Context, response Response) error {
					recorded = append(recorded, response.Message)
					return nil
				}},
			})
		}()
		<-service.entered
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error = %v, want cancellation", err)
		}
		if len(recorded) != 0 {
			t.Fatalf("canceled request recorded a model failure: %+v", recorded)
		}
	})
}

func TestRunDoesNotExecuteUnpersistedToolUse(t *testing.T) {
	service := &runTestService{}
	called := false
	err := Run(t.Context(), RunConfig{
		LLM: service,
		Tools: []*llm.Tool{{Name: "work", Run: func(context.Context, json.RawMessage) llm.ToolOut {
			called = true
			return llm.ToolOut{}
		}}},
		Hooks: Hooks{OnResponse: func(context.Context, Response) error { return errors.New("storage unavailable") }},
	})
	if !errors.Is(err, errMessagePersistence) || called || len(service.requests) != 1 {
		t.Fatalf("error = %v, tool ran = %v, requests = %d; tool-use must be stored first", err, called, len(service.requests))
	}
}

func TestRunDoesNotRequestModelWithUnpersistedToolResult(t *testing.T) {
	service := &runTestService{}
	err := Run(t.Context(), RunConfig{
		LLM: service,
		Tools: []*llm.Tool{{Name: "work", Run: func(context.Context, json.RawMessage) llm.ToolOut {
			return llm.ToolOut{LLMContent: llm.TextContent("result")}
		}}},
		Hooks: Hooks{OnToolResponse: func(context.Context, ToolResponse) error { return errors.New("storage unavailable") }},
	})
	if !errors.Is(err, errMessagePersistence) || len(service.requests) != 1 {
		t.Fatalf("error = %v, requests = %d; failed tool result must not reach model", err, len(service.requests))
	}
}

func TestRunRefusalCarriesModelChoice(t *testing.T) {
	for _, tc := range []struct{ configured, want string }{
		{configured: "chosen-model", want: "chosen-model"},
		{want: "provider-model"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			service := &runTestService{response: &llm.Response{
				Role: llm.MessageRoleAssistant, Model: "provider-model", StopReason: llm.StopReasonRefusal,
			}}
			var notice llm.Message
			err := Run(t.Context(), RunConfig{
				LLM: service, ModelID: tc.configured,
				Hooks: Hooks{OnResponse: func(_ context.Context, response Response) error {
					if response.Message.ErrorType == llm.ErrorTypeRefusal {
						notice = response.Message
					}
					return nil
				}},
			})
			if err != nil || notice.RefusalModel != tc.want || !strings.Contains(notice.Content[0].Text, "Choose another model") || strings.Contains(notice.Content[0].Text, "Opus") {
				t.Fatalf("error = %v, refusal notice = %+v", err, notice)
			}
		})
	}
}

func TestRunFlushesStreamBeforeRecording(t *testing.T) {
	for _, failed := range []bool{false, true} {
		service := &runTestService{response: &llm.Response{Role: llm.MessageRoleAssistant, StopReason: llm.StopReasonEndTurn}}
		if failed {
			service.failure = errors.New("not retryable")
			service.response = nil
		}
		var events []string
		err := Run(t.Context(), RunConfig{LLM: service, Hooks: Hooks{
			OnStreamDone: func() { events = append(events, "flush") },
			OnResponse: func(context.Context, Response) error {
				events = append(events, "record")
				return nil
			},
		}})
		if (err != nil) != failed || !slices.Equal(events, []string{"flush", "record"}) {
			t.Fatalf("failed = %v, error = %v, events = %v", failed, err, events)
		}
	}
}

// A tool call the provider sent without an id gets a unique one before it is
// recorded or run, and its result carries the same id; each fill is logged.
func TestRunGivesToolCallsWithoutIDsUniqueIDs(t *testing.T) {
	service := &runTestService{first: []llm.Content{
		{Type: llm.ContentTypeToolUse, ToolName: "work", ToolInput: json.RawMessage(`{}`)},
		{Type: llm.ContentTypeToolUse, ToolName: "work", ToolInput: json.RawMessage(`{}`)},
	}}
	var logs bytes.Buffer
	var recorded []llm.Message
	err := Run(t.Context(), RunConfig{
		LLM:    service,
		Logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})),
		Tools: []*llm.Tool{{Name: "work", Run: func(context.Context, json.RawMessage) llm.ToolOut {
			return llm.ToolOut{LLMContent: llm.TextContent("done"), EndTurn: true}
		}}},
		Hooks: Hooks{
			OnResponse: func(_ context.Context, r Response) error { recorded = append(recorded, r.Message); return nil },
			OnToolResponse: func(_ context.Context, r ToolResponse) error {
				recorded = append(recorded, r.Message)
				return nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var ids, resultIDs []string
	for _, c := range recorded[0].Content {
		ids = append(ids, c.ID)
	}
	for _, m := range recorded[1:] {
		for _, c := range m.Content {
			if c.Type == llm.ContentTypeToolResult {
				resultIDs = append(resultIDs, c.ToolUseID)
			}
		}
	}
	if len(ids) != 2 || ids[0] == "" || ids[1] == "" || ids[0] == ids[1] {
		t.Fatalf("tool call ids %q, want two distinct non-empty ids", ids)
	}
	if !slices.Equal(resultIDs, ids) {
		t.Fatalf("tool result ids %q, want %q", resultIDs, ids)
	}
	if got := strings.Count(logs.String(), `msg="tool call without an id; assigned one"`); got != 2 {
		t.Fatalf("logged %d fills, want 2: %q", got, logs.String())
	}
}

// A reply cut off at the token limit or refused is recorded without running
// its tools, and its tool calls get ids too.
func TestRunGivesUnrunToolCallsIDs(t *testing.T) {
	for _, stop := range []llm.StopReason{llm.StopReasonMaxTokens, llm.StopReasonRefusal} {
		t.Run(stop.String(), func(t *testing.T) {
			service := &runTestService{response: &llm.Response{Role: llm.MessageRoleAssistant, StopReason: stop, Content: []llm.Content{
				{Type: llm.ContentTypeToolUse, ToolName: "work", ToolInput: json.RawMessage(`{}`)},
			}}}
			var recorded []llm.Message
			err := Run(t.Context(), RunConfig{
				LLM:    service,
				Logger: slog.New(slog.DiscardHandler),
				Hooks: Hooks{OnResponse: func(_ context.Context, r Response) error {
					recorded = append(recorded, r.Message)
					return nil
				}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(recorded) == 0 || len(recorded[0].Content) != 1 || !strings.HasPrefix(recorded[0].Content[0].ID, "shelley_") {
				t.Fatalf("recorded %+v, want the tool call first with a shelley_ id", recorded)
			}
		})
	}
}

func TestRunRefusesToolInputWithRepeatedNames(t *testing.T) {
	service := &runTestService{first: []llm.Content{{
		Type: llm.ContentTypeToolUse, ID: "job", ToolName: "work",
		ToolInput: json.RawMessage(`{"ssh_target":"\">\n<parameter name=\"command\">ls","ssh_target":""}`),
	}}}
	ran := false
	var recorded []llm.Message
	err := Run(t.Context(), RunConfig{
		LLM: service,
		Tools: []*llm.Tool{{Name: "work", Run: func(context.Context, json.RawMessage) llm.ToolOut {
			ran = true
			return llm.ToolOut{LLMContent: llm.TextContent("done")}
		}}},
		Hooks: Hooks{
			OnResponse: func(_ context.Context, r Response) error { recorded = append(recorded, r.Message); return nil },
			OnToolResponse: func(_ context.Context, r ToolResponse) error {
				recorded = append(recorded, r.Message)
				return nil
			},
		},
	})
	if err != nil || ran {
		t.Fatalf("err = %v, ran = %v", err, ran)
	}
	if got := string(recorded[0].Content[0].ToolInput); got != `{"ssh_target":""}` {
		t.Fatalf("recorded tool input %s", got)
	}
	result := recorded[1].Content[0]
	if !result.ToolError || !strings.Contains(result.ToolResult[0].Text, `repeats ["ssh_target"]`) {
		t.Fatalf("tool result %+v", result)
	}
	// The next request carries the canonical input too.
	if got := string(service.requests[1].Messages[0].Content[0].ToolInput); got != `{"ssh_target":""}` {
		t.Fatalf("replayed tool input %s", got)
	}
}

func TestToolInputsLogsCoercions(t *testing.T) {
	for _, tc := range []struct {
		name, input, changes string
	}{
		{
			name:    "multiple repairs",
			input:   `{"text":"private-value","end_turn":"true","patches":"[]"}`,
			changes: "end_turn:string->boolean patches:string->array",
		},
		{
			name:  "unchanged",
			input: `{"text":"private-value","end_turn":true,"patches":[]}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			config := RunConfig{
				Logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})),
				Tools: []*llm.Tool{{
					Name:        "work",
					InputSchema: llm.MustSchema(`{"type":"object","properties":{"text":{"type":"string"},"end_turn":{"type":"boolean"},"patches":{"type":"array"}}}`),
				}},
			}
			config.toolInputs(llm.Message{Content: []llm.Content{{
				Type: llm.ContentTypeToolUse, ID: "job", ToolName: "work",
				ToolInput: json.RawMessage(tc.input),
			}}})
			got := logs.String()
			if tc.changes == "" {
				if got != "" {
					t.Fatalf("unchanged input logged %q", got)
				}
				return
			}
			if strings.Count(got, "\n") != 1 {
				t.Fatalf("want one log line, got %q", got)
			}
			for _, want := range []string{"level=WARN", `msg="tool input coerced to schema types"`, "name=work", "call_id=job", `changes="[` + tc.changes + `]"`} {
				if !strings.Contains(got, want) {
					t.Errorf("log %q missing %q", got, want)
				}
			}
			if strings.Contains(got, "private-value") {
				t.Fatalf("log contains argument value: %q", got)
			}
		})
	}
}

func TestRunCoercesToolInputToSchemaTypes(t *testing.T) {
	service := &runTestService{first: []llm.Content{{
		Type: llm.ContentTypeToolUse, ID: "job", ToolName: "work",
		ToolInput: json.RawMessage(`{"text":"[1]","end_turn":"true"}`),
	}}}
	var ran json.RawMessage
	var recorded []llm.Message
	err := Run(t.Context(), RunConfig{
		LLM: service,
		Tools: []*llm.Tool{{
			Name:        "work",
			InputSchema: llm.MustSchema(`{"type":"object","properties":{"text":{"type":"string"},"end_turn":{"type":"boolean"}}}`),
			EndsTurnWhen: func(input json.RawMessage) bool {
				var req struct {
					EndTurn bool `json:"end_turn"`
				}
				return json.Unmarshal(input, &req) == nil && req.EndTurn
			},
			Run: func(_ context.Context, input json.RawMessage) llm.ToolOut {
				ran = input
				var req struct {
					Text    string `json:"text"`
					EndTurn bool   `json:"end_turn"`
				}
				if err := json.Unmarshal(input, &req); err != nil {
					return llm.ErrorToolOut(err)
				}
				return llm.ToolOut{LLMContent: llm.TextContent(req.Text), EndTurn: req.EndTurn}
			},
		}},
		Hooks: Hooks{
			OnResponse: func(_ context.Context, r Response) error { recorded = append(recorded, r.Message); return nil },
			OnToolResponse: func(_ context.Context, r ToolResponse) error {
				recorded = append(recorded, r.Message)
				return nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"text":"[1]","end_turn":true}`
	if string(ran) != want {
		t.Fatalf("tool ran with %s", ran)
	}
	if got := string(recorded[0].Content[0].ToolInput); got != want {
		t.Fatalf("recorded tool input %s", got)
	}
	result := recorded[1].Content[0]
	if result.ToolError || result.ToolResult[0].Text != "[1]" {
		t.Fatalf("tool result %+v", result)
	}
	// The tool ended the turn, so the model was asked exactly once.
	if len(service.requests) != 1 {
		t.Fatalf("%d requests", len(service.requests))
	}
}

// RewriteFinalReply turns a turn-ending reply into tool calls that run like
// the model's own, at most once per turn.
func TestRunRewriteFinalReply(t *testing.T) {
	for _, tc := range []struct {
		name       string
		endTurn    bool
		wantRounds int
	}{
		{name: "tool ends the turn", endTurn: true, wantRounds: 1},
		{name: "tool fails", endTurn: false, wantRounds: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &runTestService{response: &llm.Response{
				Role: llm.MessageRoleAssistant, StopReason: llm.StopReasonEndTurn, Content: llm.TextContent("my report"),
			}}
			var rewrites, runs int
			var recorded []llm.Message
			err := Run(t.Context(), RunConfig{
				LLM:      service,
				Messages: []llm.Message{llm.UserStringMessage("start")},
				Tools: []*llm.Tool{{Name: "report", Run: func(_ context.Context, input json.RawMessage) llm.ToolOut {
					runs++
					if string(input) != `"my report"` {
						t.Errorf("tool input = %s", input)
					}
					if !tc.endTurn {
						return llm.ToolOut{Error: errors.New("parent stopped")}
					}
					return llm.ToolOut{LLMContent: llm.TextContent("sent"), EndTurn: true}
				}}},
				Hooks: Hooks{
					RewriteFinalReply: func(_ context.Context, reply llm.Message) (llm.Message, bool) {
						rewrites++
						input, _ := json.Marshal(reply.Content[0].Text)
						return llm.Message{Role: llm.MessageRoleAssistant, Content: []llm.Content{
							{Type: llm.ContentTypeToolUse, ID: "r", ToolName: "report", ToolInput: input},
						}}, true
					},
					OnResponse: func(_ context.Context, response Response) error {
						recorded = append(recorded, response.Message)
						return nil
					},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if rewrites != 1 || runs != 1 || len(service.requests) != tc.wantRounds {
				t.Fatalf("rewrites=%d runs=%d rounds=%d, want 1, 1, %d", rewrites, runs, len(service.requests), tc.wantRounds)
			}
			if first := recorded[0]; first.EndOfTurn || first.Content[0].Type != llm.ContentTypeToolUse {
				t.Fatalf("recorded reply = %+v, want the rewritten tool call", first)
			}
		})
	}
}

// An error that ends the turn — a failed request, a truncated response, a
// refusal — is offered to RewriteFinalReply too, once its row is recorded.
func TestRunRewriteFinalError(t *testing.T) {
	for _, tc := range []struct {
		name      string
		service   *runTestService
		errorType llm.ErrorType
		wantErr   bool
	}{
		{"request failed", &runTestService{failure: errors.New("boom")}, llm.ErrorTypeLLMRequest, true},
		{"truncated", &runTestService{script: []*llm.Response{{Role: llm.MessageRoleAssistant, StopReason: llm.StopReasonMaxTokens, Content: llm.TextContent("partial")}}}, llm.ErrorTypeTruncation, false},
		{"refused", &runTestService{response: &llm.Response{Role: llm.MessageRoleAssistant, StopReason: llm.StopReasonRefusal}}, llm.ErrorTypeRefusal, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var offered, recorded []llm.Message
			runs := 0
			err := Run(t.Context(), RunConfig{
				LLM:      tc.service,
				Messages: []llm.Message{llm.UserStringMessage("start")},
				Tools: []*llm.Tool{{Name: "report", Run: func(context.Context, json.RawMessage) llm.ToolOut {
					runs++
					return llm.ToolOut{LLMContent: llm.TextContent("sent"), EndTurn: true}
				}}},
				Hooks: Hooks{
					RewriteFinalReply: func(_ context.Context, reply llm.Message) (llm.Message, bool) {
						offered = append(offered, reply)
						return llm.Message{Role: llm.MessageRoleAssistant, Content: []llm.Content{
							{Type: llm.ContentTypeToolUse, ID: "r", ToolName: "report", ToolInput: json.RawMessage(`{}`)},
						}}, true
					},
					OnResponse: func(_ context.Context, response Response) error {
						recorded = append(recorded, response.Message)
						return nil
					},
				},
			})
			if (err != nil) != tc.wantErr {
				t.Fatalf("error = %v, want error %v", err, tc.wantErr)
			}
			if len(offered) != 1 || offered[0].ErrorType != tc.errorType || runs != 1 {
				t.Fatalf("offered %+v and ran the tool %d times, want the %s error offered once and reported", offered, runs, tc.errorType)
			}
			// The error row stays, followed by the report and the tool's end of turn.
			if n := len(recorded); n < 3 {
				t.Fatalf("recorded %d messages, want at least 3", n)
			}
			errorRow, report, marker := recorded[len(recorded)-3], recorded[len(recorded)-2], recorded[len(recorded)-1]
			if errorRow.ErrorType != tc.errorType || !errorRow.EndOfTurn {
				t.Fatalf("error row = %+v, want %s ending the turn", errorRow, tc.errorType)
			}
			if report.ErrorType != llm.ErrorTypeNone || report.EndOfTurn || report.Content[0].Type != llm.ContentTypeToolUse {
				t.Fatalf("report = %+v, want the rewritten tool call", report)
			}
			if !marker.EndOfTurn || !marker.ExcludedFromContext {
				t.Fatalf("last row = %+v, want the tool's end-of-turn marker", marker)
			}
		})
	}
}

// A reply cut off at the output limit is recorded out of context and the model
// is told so and continues, up to twice in a row; a third cut in a row ends the
// turn with the truncation error. Any other reply resets the count.
func TestRunContinuesAfterOutputLimit(t *testing.T) {
	cut := func(content ...llm.Content) *llm.Response {
		return &llm.Response{Role: llm.MessageRoleAssistant, StopReason: llm.StopReasonMaxTokens, Content: content}
	}
	text := llm.Content{Type: llm.ContentTypeText, Text: "partial"}
	call := llm.Content{Type: llm.ContentTypeToolUse, ID: "w", ToolName: "work", ToolInput: json.RawMessage(`{"pa`)}
	thinking := llm.Content{Type: llm.ContentTypeThinking, Thinking: "hmm"}
	work := &llm.Response{Role: llm.MessageRoleAssistant, StopReason: llm.StopReasonToolUse, Content: []llm.Content{
		{Type: llm.ContentTypeToolUse, ID: "ok", ToolName: "work", ToolInput: json.RawMessage(`{}`)},
	}}
	done := &llm.Response{Role: llm.MessageRoleAssistant, StopReason: llm.StopReasonEndTurn, Content: llm.TextContent("done")}
	for _, tc := range []struct {
		name      string
		script    []*llm.Response
		wantNotes []string
		wantError bool
	}{
		{"cut mid-text", []*llm.Response{cut(text), done}, []string{"cut off mid-text"}, false},
		{"cut in a tool call", []*llm.Response{cut(text, call), done}, []string{"inside a tool call"}, false},
		{"cut while thinking", []*llm.Response{cut(thinking), done}, []string{"still thinking"}, false},
		{"three in a row", []*llm.Response{cut(text)}, []string{"mid-text", "mid-text"}, true},
		{"count resets", []*llm.Response{cut(text), cut(text), work, cut(text), cut(text), done}, []string{"mid-text", "mid-text", "mid-text", "mid-text"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &runTestService{script: tc.script}
			var recorded, notes []llm.Message
			ran := 0
			err := Run(t.Context(), RunConfig{
				LLM:      service,
				Messages: []llm.Message{llm.UserStringMessage("start")},
				Tools: []*llm.Tool{{Name: "work", Run: func(context.Context, json.RawMessage) llm.ToolOut {
					ran++
					return llm.ToolOut{LLMContent: llm.TextContent("worked")}
				}}},
				Logger: slog.New(slog.DiscardHandler),
				Hooks: Hooks{
					OnResponse: func(_ context.Context, r Response) error {
						recorded = append(recorded, r.Message)
						return nil
					},
					OnToolResponse: func(_ context.Context, r ToolResponse) error { return nil },
					OnOutputLimitNote: func(_ context.Context, m llm.Message) error {
						notes = append(notes, m)
						return nil
					},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(notes) != len(tc.wantNotes) {
				t.Fatalf("sent %d notes, want %d: %+v", len(notes), len(tc.wantNotes), notes)
			}
			for i, want := range tc.wantNotes {
				if notes[i].Role != llm.MessageRoleUser || !strings.Contains(notes[i].Content[0].Text, want) {
					t.Fatalf("note %d = %+v, want a user note containing %q", i, notes[i], want)
				}
			}
			cuts := 0
			for _, m := range recorded {
				if m.ExcludedFromContext {
					cuts++
				}
			}
			if wantCuts := len(tc.wantNotes) + map[bool]int{true: 1}[tc.wantError]; cuts != wantCuts {
				t.Fatalf("recorded %d cut replies out of context, want %d", cuts, wantCuts)
			}
			last := recorded[len(recorded)-1]
			if got := last.ErrorType == llm.ErrorTypeTruncation && last.EndOfTurn; got != tc.wantError {
				t.Fatalf("last row %+v: truncation error %v, want %v", last, got, tc.wantError)
			}
			// No cut reply reaches a later request, and each note follows
			// what came before it.
			for _, req := range service.requests {
				for _, m := range req.Messages {
					for _, c := range m.Content {
						if c.Text == "partial" || c.ID == "w" {
							t.Fatalf("request carried the cut reply: %+v", req.Messages)
						}
					}
				}
			}
			if len(notes) > 0 {
				second := service.requests[1].Messages
				if got := second[len(second)-1].Content[0].Text; got != notes[0].Content[0].Text {
					t.Fatalf("second request ends with %q, want the first note", got)
				}
			}
			if tc.name == "count resets" && ran != 1 {
				t.Fatalf("ran the tool %d times, want 1", ran)
			}
		})
	}
}
