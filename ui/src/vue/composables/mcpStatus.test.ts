import assert from "node:assert/strict";
import { JSDOM } from "jsdom";

const dom = new JSDOM("<body></body>", { url: "http://localhost/" });
Object.assign(globalThis, {
  window: dom.window,
  localStorage: dom.window.localStorage,
  CustomEvent: dom.window.CustomEvent,
});
const { applyMcpServerStatus, useMcpStatusRevision } = await import("./mcpStatus");

const heard: Array<{ text: string; politeness: string }> = [];
dom.window.addEventListener("shelley:a11y-announce", (event) => {
  const { text, politeness } = (event as CustomEvent).detail;
  heard.push({ text, politeness });
});
const revision = useMcpStatusRevision();

// A routine first connect reloads an open pane but says nothing.
applyMcpServerStatus({ server: "linear", status: "connected", previous: "" });
assert.equal(revision.value, 1);
assert.deepEqual(heard, []);

applyMcpServerStatus({ server: "linear", status: "signed_in", previous: "signing_in" });
assert.deepEqual(heard, [{ text: "Signed in to linear.", politeness: "polite" }]);
assert.equal(revision.value, 2);

console.log("mcpStatus composable tests passed");
