import assert from "node:assert/strict";
import { JSDOM } from "jsdom";

const dom = new JSDOM("<body></body>", { url: "http://localhost/" });
Object.assign(globalThis, {
  window: dom.window,
  localStorage: dom.window.localStorage,
  CustomEvent: dom.window.CustomEvent,
});
const { applyHerdAttention, useHerdAttention } = await import("./herdAttention");

const heard: Array<{ text: string; politeness: string }> = [];
dom.window.addEventListener("shelley:a11y-announce", (event) => {
  const { text, politeness } = (event as CustomEvent).detail;
  heard.push({ text, politeness });
});
const exited = {
  herd_id: "h",
  herd_name: "Auth",
  member_id: "m",
  label: "tests",
  kind: "exited",
  exit_code: 1,
};
const { count, revision } = useHerdAttention();

// A connect snapshot (no transition) updates the count silently.
applyHerdAttention({ items: [exited] });
assert.equal(count.value, 1);
assert.deepEqual(heard, []);

// A live change speaks its transition once; an exit with a failing code is assertive.
applyHerdAttention({ items: [exited], transition: exited });
assert.deepEqual(heard, [{ text: "Herd Auth: tests exited, code 1", politeness: "assertive" }]);

// An acknowledgement (set shrinks, no transition) is silent.
applyHerdAttention({ items: null });
assert.equal(count.value, 0);
assert.equal(heard.length, 1);
assert.equal(revision.value, 3);

// A linked conversation waiting on the user is not spoken while it is the one
// on screen (its own turn-end speech covers it); elsewhere it is.
const needsUser = {
  ...exited,
  label: "reviewer",
  kind: "needs_user",
  exit_code: undefined,
  conversation_id: "c1",
};
applyHerdAttention({ items: [needsUser], transition: needsUser }, "c1");
assert.equal(count.value, 1);
assert.equal(heard.length, 1);
applyHerdAttention({ items: [needsUser], transition: needsUser }, "c2");
assert.equal(heard.length, 2);
assert.deepEqual(heard.slice(1), [{ text: "Herd Auth: reviewer needs you", politeness: "polite" }]);
// An exit is spoken even while its member's conversation is on screen.
applyHerdAttention({ items: [exited], transition: { ...exited, conversation_id: "c1" } }, "c1");
assert.equal(heard.length, 3);
heard.length = 1;

// Muted in the accessibility preferences: the count still moves, nothing is spoken.
dom.window.localStorage.setItem("shelley-herd-announcements-muted", "1");
const waiting = { ...exited, kind: "waiting", exit_code: undefined };
applyHerdAttention({ items: [waiting], transition: waiting });
assert.equal(count.value, 1);
assert.equal(heard.length, 1);

console.log("herdAttention composable tests passed");
