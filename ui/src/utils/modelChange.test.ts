import assert from "node:assert/strict";
import { modelChangeAnnouncement, modelChangeData, routingNoticeAnnouncement } from "./modelChange";

// A profile switch says every part of it, in the order the chips show it.
assert.equal(
  modelChangeAnnouncement({
    profile_to: "Lean",
    from: "claude-opus-4.8",
    to: "predictable",
    reasoning_to: "low",
    tools_on: ["browser"],
    tools_off: ["bash", "subagent"],
    compact_nudge_tokens: 120000,
    system_prompt_changed: true,
  }),
  "Profile changed to Lean; model changed from Claude Opus 4.8 to predictable; " +
    "reasoning changed to low; tools turned on: browser; tools turned off: bash, subagent; " +
    "compaction nudge set to 120k tokens; system prompt changed.",
);

// A display name the server recorded wins over the id.
assert.equal(
  modelChangeAnnouncement({ from: "a", from_display: "Model A", to: "b", to_display: "Model B" }),
  "Model changed from Model A to Model B.",
);

// The Compact in Place button and /goal turn one tool on.
assert.equal(
  modelChangeAnnouncement({
    tools_on: ["compact_in_place"],
    text: "Enabled the compact_in_place tool.",
  }),
  "Tools turned on: compact_in_place.",
);

// Informational markers (bare /model, errors) are not settings changes.
assert.equal(modelChangeAnnouncement({ text: "Current model: predictable" }), "");
assert.equal(modelChangeAnnouncement(modelChangeData({ user_data: "not json" })), "");
assert.equal(
  modelChangeAnnouncement(
    modelChangeData({ user_data: JSON.stringify({ profile_to: "Default" }) }),
  ),
  "Profile changed to Default.",
);

// The keep-warm window, including turning it off.
assert.equal(
  modelChangeAnnouncement({ cache_keep_warm_minutes: 20 }),
  "Cache kept warm for 20 minutes.",
);
assert.equal(modelChangeAnnouncement({ cache_keep_warm_minutes: 0 }), "Cache warming turned off.");

// A +Profile turn's boundaries say whose settings run, not a change.
assert.equal(
  modelChangeAnnouncement({ profile_to: "Probe", profile_mention_phase: "start" }),
  "Running as Probe.",
);
assert.equal(
  modelChangeAnnouncement({ profile_to: "Default", profile_mention_phase: "end" }),
  "Back to Default.",
);

console.log("modelChange announcements passed");

// A provider routing notice says which model served instead of which; the
// transcript's arrow between the two is hidden from VoiceOver.
{
  const routing = modelChangeData({
    user_data: JSON.stringify({
      text: "x",
      routing: {
        title: "Provider routed this response",
        from: "Claude Opus 4.8",
        to: "Claude Sonnet 4.6",
        detail: "You requested Claude Opus 4.8.",
        recovered: false,
      },
    }),
  }).routing;
  assert.ok(routing);
  assert.equal(
    routingNoticeAnnouncement(routing),
    "Model change notice. Provider routed this response: Claude Opus 4.8 to Claude Sonnet 4.6.",
  );
}
