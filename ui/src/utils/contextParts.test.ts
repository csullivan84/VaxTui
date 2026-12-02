import assert from "node:assert/strict";
import { contextPartsLines } from "./contextParts";

assert.deepEqual(contextPartsLines({ total: 0, parts: [] }), {
  items: [],
  note: "Shown after the next model request.",
});

const lines = contextPartsLines({
  total: 30000,
  parts: [
    { label: "System prompt (instructions, AGENTS.md, skills)", tokens: 12000 },
    { label: "Tool definitions (9 tools)", tokens: 8000 },
    { label: "Conversation", tokens: 10000 },
  ],
});
assert.equal(lines.items.length, 3);
assert.match(lines.items[0], /^System prompt \(instructions, AGENTS\.md, skills\): 12k tokens$/);
assert.match(lines.items[2], /^Conversation: 10k tokens$/);
assert.match(lines.note, /^Last request: 30k tokens\./);

console.log("contextParts tests passed");
