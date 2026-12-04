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
assert.equal(
  goalStatusLine(goal({ waiting: "background job: npm run dev" })),
  "Goal: make the tests pass. Active, turn 3 of 25, waiting on background job: npm run dev.",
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
assert.equal(
  goalAnnouncement(goal({}), goal({ status: "checking", verify: "make test" })),
  "Checking the work: the verify command, then a reviewer.",
);
assert.equal(
  goalAnnouncement(goal({}), goal({ status: "checking" })),
  "Checking the work: a reviewer.",
);
assert.equal(goalAnnouncement(goal({}), goal({ status: "off" })), "Goal stopped.");

// A check on the background model names that model.
assert.equal(
  goalStatusLine(goal({ status: "checking", reviewer_model: "Claude Haiku 5.5" })),
  "Goal: make the tests pass. Checking the work on Claude Haiku 5.5.",
);
assert.equal(
  goalAnnouncement(
    goal({}),
    goal({ status: "checking", verify: "make test", reviewer_model: "Claude Haiku 5.5" }),
  ),
  "Checking the work: the verify command, then a reviewer on Claude Haiku 5.5.",
);
// Stopping a paused goal, or one being checked, is spoken too.
assert.equal(
  goalAnnouncement(goal({ status: "paused", reason: "x" }), goal({ status: "off", generation: 2 })),
  "Goal stopped.",
);
assert.equal(
  goalAnnouncement(goal({ status: "checking" }), goal({ status: "off", generation: 2 })),
  "Goal stopped.",
);
assert.equal(
  goalAnnouncement(goal({ status: "paused", reason: "x" }), goal({ turns: 3 })),
  "Goal resumed.",
);
// /goal resume starts a new generation of the same objective.
assert.equal(
  goalAnnouncement(goal({ status: "paused", reason: "x" }), goal({ generation: 2 })),
  "Goal resumed.",
);
// A new objective is a new goal, whatever came before.
assert.equal(
  goalAnnouncement(
    goal({ status: "paused", reason: "x" }),
    goal({ objective: "ship it", generation: 2 }),
  ),
  "Goal set.",
);
assert.equal(goalAnnouncement(goal({ status: "done" }), goal({ generation: 2 })), "Goal set.");
assert.equal(goalAnnouncement(goal({ status: "off" }), goal({ generation: 2 })), "Goal set.");
assert.equal(goalAnnouncement(null, goal({ status: "paused", reason: "x" })), null);
// A wait that starts is announced once, for the same goal.
assert.equal(
  goalAnnouncement(goal({}), goal({ waiting: "subagent build-fix" })),
  "Goal waiting on subagent build-fix.",
);
assert.equal(
  goalAnnouncement(goal({ waiting: "subagent a" }), goal({ waiting: "subagent b" })),
  null,
);
assert.equal(
  goalAnnouncement(goal({}), goal({ generation: 2, waiting: "subagent a" })),
  "Goal set.",
);
// A new goal replacing a checking one is not a rejection.
assert.equal(goalAnnouncement(goal({ status: "checking" }), goal({ generation: 2 })), "Goal set.");

console.log("goalStatus tests passed");

// A goal that stops waiting on work after its wait limit says so once; the
// wait ending on its own is not spoken.
const waitingOnDev = goal({ waiting: "background job: npm run dev", wait_limit_minutes: 30 });
assert.equal(
  goalAnnouncement(
    waitingOnDev,
    goal({ turns: 3, wait_limit_minutes: 30, wait_expired: "background job: npm run dev" }),
  ),
  "Goal stopped waiting on background job: npm run dev after 30 minutes.",
);
assert.equal(
  goalAnnouncement(
    goal({ waiting: "subagent s", wait_limit_minutes: 1 }),
    goal({ wait_limit_minutes: 1, wait_expired: "subagent s" }),
  ),
  "Goal stopped waiting on subagent s after 1 minute.",
);
assert.equal(goalAnnouncement(waitingOnDev, goal({ turns: 3, wait_limit_minutes: 30 })), null);
assert.equal(
  goalAnnouncement(
    goal({ wait_expired: "background job: npm run dev", wait_limit_minutes: 30 }),
    goal({ turns: 3, wait_expired: "background job: npm run dev", wait_limit_minutes: 30 }),
  ),
  null,
);
