import assert from "node:assert/strict";
import { conversationGoal, goalAnnouncement, goalStatusLine, type Goal } from "./goalStatus";

const goal = (over: Partial<Goal>): Goal => ({
  objective: "make the tests pass",
  status: "active",
  turns: 2,
  limit: 25,
  generation: 1,
  ...over,
});

assert.equal(conversationGoal({ conversation_options: "" }), null);
assert.equal(conversationGoal({ conversation_options: "{}" }), null);
assert.equal(
  conversationGoal({ conversation_options: JSON.stringify({ goal: goal({}) }) })?.objective,
  "make the tests pass",
);

assert.equal(goalStatusLine(goal({})), "Goal: make the tests pass. Active, turn 3 of 25.");
assert.equal(
  goalStatusLine(goal({ status: "paused", reason: "turn limit, 25 turns" })),
  "Goal: make the tests pass. Paused: turn limit, 25 turns. Send /goal resume to continue.",
);
assert.equal(
  goalStatusLine(goal({ status: "checking" })),
  "Goal: make the tests pass. Checking the work.",
);
assert.equal(
  goalStatusLine(goal({ status: "done" })),
  "Goal: make the tests pass. Done: the reviewer accepted it.",
);
assert.equal(goalStatusLine(goal({ status: "off" })), null);
assert.equal(goalStatusLine(null), null);

// Acceptance, rejection and pauses are announced; counting turns is not.
assert.equal(
  goalAnnouncement(goal({ status: "checking" }), goal({ status: "done" })),
  "Goal accepted: the reviewer confirmed it is met.",
);
assert.equal(
  goalAnnouncement(goal({ status: "checking" }), goal({ status: "active", turns: 3 })),
  "Goal not accepted yet. The agent keeps working.",
);
assert.equal(
  goalAnnouncement(goal({}), goal({ status: "paused", reason: "stopped by you" })),
  "Goal paused: stopped by you.",
);
assert.equal(goalAnnouncement(goal({}), goal({ turns: 3 })), null);
assert.equal(goalAnnouncement(goal({}), goal({ status: "checking" })), null);
assert.equal(goalAnnouncement(null, goal({ status: "paused", reason: "x" })), null);
// A new goal replacing a checking one is not a rejection.
assert.equal(goalAnnouncement(goal({ status: "checking" }), goal({ generation: 2 })), null);

console.log("goalStatus tests passed");
