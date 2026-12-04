package server

import (
	"context"
	"encoding/json"
	"fmt"

	"shelley.exe.dev/featureflags"
)

// FlagPerformanceHUD overlays a small heads-up display in the web UI showing
// live counters of hot reactive recomputations (message coalescing, render
// model rebuilds, markdown parses, scroll/resize handler fires, store
// notifications, ...). The counters themselves are always collected — they
// are plain Map increments, cheap enough to leave on — and are accessible
// from the browser console via window.__shelleyPerf regardless of the flag.
// The flag only controls whether the HUD overlay renders.
var FlagPerformanceHUD = featureflags.Register(featureflags.Flag{
	Name:        "performance-hud",
	Description: "Show a heads-up display of UI recomputation counters (also available via __shelleyPerf in the console).",
	Default:     false,
})

// FlagCompactSendThresholds defaults the composer to Compact and send once
// the context reaches 200k tokens.
var FlagCompactSendThresholds = featureflags.Register(featureflags.Flag{
	Name:        "compact-send-thresholds",
	Description: "Default the composer to Compact and send once the context reaches 200k tokens.",
	Default:     false,
})

// FlagNextPromptSuggestions asks the model, after each top-level turn, what
// the user will likely type next, and offers it in the empty composer.
var FlagNextPromptSuggestions = featureflags.Register(featureflags.Flag{
	Name:        "next-prompt-suggestions",
	Description: "After each turn, suggest the next message in the empty composer (Tab accepts). Costs one extra model request per turn, mostly prompt-cached where the model caches.",
	Default:     false,
})

// FlagConversationChapters indexes each top-level conversation into
// chapters in the background, shown in the table of contents, the transcript
// (as headings) and drawer search.
var FlagConversationChapters = featureflags.Register(featureflags.Flag{
	Name:        "conversation-chapters",
	Description: "Index conversations into chapters, shown as headings in the transcript, in Jump to and in drawer search. Costs one background-model request (the Background model setting, else a cheap model) per four messages you type; nothing when neither is available.",
	Default:     false,
})

// FlagNameSuggestions offers Suggest buttons in the /rename and /tag
// editors.
var FlagNameSuggestions = featureflags.Register(featureflags.Flag{
	Name:        "name-and-tag-suggestions",
	Description: "Offer Suggest a name and Suggest tags in the /rename and /tag editors. Each click costs one background-model request (the Background model setting, else a cheap model); nothing when neither is available.",
	Default:     false,
})

// FlagAskShelleySearch offers "Ask Shelley" in conversation search: it seeds a
// reused search conversation with the ordinary results and lets the model
// summarise them. Each ask costs at least one model request, and the model
// may run tool turns against the history database.
var FlagAskShelleySearch = featureflags.Register(featureflags.Flag{
	Name:        "ask-shelley-search",
	Description: "Offer Ask Shelley in conversation search: a search chat summarises the results. Each ask costs at least one model request, possibly more if it reads the history database.",
	Default:     false,
})

// FlagGoalWaitLimitMinutes bounds how long a goal waits on delegated work
// (a background job or a subagent) that never ends, such as a dev server.
var FlagGoalWaitLimitMinutes = featureflags.Register(featureflags.Flag{
	Name:        "goal-wait-limit-minutes",
	Description: "Minutes a /goal waits on a background job or subagent before it stops waiting and gives the agent a turn; the work keeps running. Each time costs one goal turn (a model request). 0 is off.",
	Default:     0.0,
})

// flagOn reports whether the boolean flag f is on: its stored override, or
// else its default.
func (s *Server) flagOn(ctx context.Context, f featureflags.Flag) (bool, error) {
	return flagValue[bool](ctx, s, f)
}

// flagValue returns flag f's stored override, or else its default.
func flagValue[T any](ctx context.Context, s *Server, f featureflags.Flag) (T, error) {
	var v T
	overrides, err := s.db.GetAllFeatureFlagOverrides(ctx)
	if err != nil {
		return v, err
	}
	raw, ok := overrides[f.Name]
	if !ok {
		v, _ = f.Default.(T)
		return v, nil
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return v, fmt.Errorf("feature flag %s: %w", f.Name, err)
	}
	return v, nil
}
