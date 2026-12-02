import assert from "node:assert/strict";
import { HOLD_MS, holdAnnouncement } from "./heldAnnouncement";

const goal = "Goal accepted: the reviewer confirmed it is met.";

// A held goal announcement survives the "Agent working" that follows at once.
const first = holdAnnouncement(null, { text: goal, hold: true }, 1000);
assert.equal(first.text, goal);
assert.deepEqual(first.held, { text: goal, until: 1000 + HOLD_MS });
const second = holdAnnouncement(first.held, { text: "Agent working" }, 1500);
assert.equal(second.text, `${goal} Agent working`);
assert.equal(second.held, null);

// The hold ends with the join: a third announcement replaces normally.
assert.equal(holdAnnouncement(second.held, { text: "Agent idle" }, 1600).text, "Agent idle");

// After the hold's time the next announcement replaces normally.
const late = holdAnnouncement(first.held, { text: "Agent working" }, 1000 + HOLD_MS);
assert.equal(late.text, "Agent working");
assert.equal(late.held, null);

// A non-held announcement with nothing held is unchanged.
assert.deepEqual(holdAnnouncement(null, { text: "Agent working" }, 0), {
  text: "Agent working",
  held: null,
});

// An empty announcement (a clear) neither joins nor ends the hold.
assert.deepEqual(holdAnnouncement(first.held, { text: "" }, 1500), { text: "", held: first.held });

// A held announcement that follows a held one keeps both.
const both = holdAnnouncement(first.held, { text: "Goal paused: x.", hold: true }, 2000);
assert.equal(both.text, `${goal} Goal paused: x.`);
assert.deepEqual(both.held, { text: both.text, until: 2000 + HOLD_MS });

console.log("heldAnnouncement tests passed");
