// A finished compaction is spoken once, live only, and the per-tool mute holds.
import assert from "node:assert/strict";
import { mountVueComponent } from "../../../../scripts/vue-component-test";

const input = { action: "compact", collapse: [{}, {}], trim: [{}] };
const result = [
  { ID: "", Type: 2, Text: "Compacted: 2 collapsed, 1 trimmed; history ~120000 -> ~40000 tokens." },
];

// A card that loads already complete says nothing.
const loaded = await mountVueComponent("src/vue/components/tools/CompactInPlaceTool.vue", {
  toolInput: input,
  isRunning: false,
  toolResult: result,
});
const win = loaded.window;
const heard: Array<{ text: string; politeness: string }> = [];
win.addEventListener("shelley:a11y-announce", (event) => {
  heard.push((event as CustomEvent).detail);
});
await loaded.flush();
loaded.close();
assert.deepEqual(heard, []);

// Running to done speaks the result once.
const live = await mountVueComponent("src/vue/components/tools/CompactInPlaceTool.vue", {
  toolInput: input,
  isRunning: true,
});
live.props.isRunning = false;
live.props.toolResult = result;
await live.flush();
live.props.executionTime = "1.2s";
await live.flush();
assert.deepEqual(heard, [
  {
    text: "Context compacted: 2 collapsed, 1 trimmed, about 120,000 to 40,000 tokens.",
    politeness: "polite",
    hold: undefined,
  },
]);
live.close();

// Muted in the accessibility preferences: silent.
heard.length = 0;
win.localStorage.setItem("shelley-muted-tool-announcements", JSON.stringify(["compact_in_place"]));
const muted = await mountVueComponent("src/vue/components/tools/CompactInPlaceTool.vue", {
  toolInput: input,
  isRunning: true,
});
muted.props.isRunning = false;
muted.props.toolResult = result;
await muted.flush();
assert.deepEqual(heard, []);
muted.close();

console.log("compactInPlaceTool announcement tests passed");
