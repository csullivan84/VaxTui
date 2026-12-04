import assert from "node:assert/strict";
import type { Message } from "../types";
import type { CoalescedItem } from "../vue/components/coalesce";
import { findJumpTarget, jumpAnnouncement } from "./jumpTargets";

let seq = 0;
function message(overrides: Partial<Message>, text?: string): CoalescedItem {
  seq++;
  const m: Message = {
    message_id: overrides.message_id || `m${seq}`,
    conversation_id: "c",
    sequence_id: seq,
    type: "agent",
    created_at: "2026-12-04T00:00:00Z",
    generation: 1,
    ...(text === undefined
      ? {}
      : { llm_data: JSON.stringify({ Role: 1, Content: [{ Type: 2, Text: text }] }) }),
    ...overrides,
  };
  return {
    type: "message",
    generation: 1,
    sourceSequenceID: seq,
    anchorKey: m.message_id,
    message: m,
  };
}
function tool(id: string, name: string, input: unknown, error = false, done = true): CoalescedItem {
  seq++;
  return {
    type: "tool",
    generation: 1,
    sourceSequenceID: seq,
    anchorKey: id,
    toolUseId: id,
    toolName: name,
    toolInput: input,
    hasResult: done,
    toolError: error,
    toolResult: done ? [{ ID: "", Type: 2, Text: error ? "exit status 1" : "ok" }] : undefined,
  };
}

const reply = message(
  { message_id: "reply", end_of_turn: true },
  "All tests pass.\nDetails follow.",
);
const thinkingOnly = message({ message_id: "toolcall", end_of_turn: false }, "");
const failed = tool("t-fail", "bash", { command: "npm test" }, true);
const passed = tool("t-ok", "bash", { command: "ls" });
const running = tool("t-run", "bash", { command: "sleep 9" }, false, false);
const errorRow = message({ message_id: "err", type: "error" }, "Rate limited by the provider");

// The newest of each kind, from the conversation's items, not the DOM.
const items = [errorRow, failed, reply, passed, thinkingOnly, running];
assert.equal(findJumpTarget(items, "reply", "all")?.item, reply, "newest agent text");
assert.equal(findJumpTarget(items, "tool", "all")?.item, passed, "newest completed tool");
assert.equal(
  findJumpTarget(items, "error", "all")?.item,
  failed,
  "a failed tool newer than an error row",
);
assert.equal(
  findJumpTarget([failed, errorRow], "error", "all")?.item,
  errorRow,
  "an error row newer than a failed tool",
);

// None.
assert.equal(findJumpTarget([reply, passed], "error", "all"), null);
assert.equal(findJumpTarget([errorRow], "tool", "all"), null);
assert.equal(findJumpTarget([], "reply", "all"), null);

// Views that hide tool rows say so instead of jumping to a hidden card.
assert.deepEqual(findJumpTarget(items, "tool", "end-of-turn"), { item: passed, hidden: true });
assert.equal(findJumpTarget(items, "reply", "end-of-turn")?.hidden, false);
assert.equal(findJumpTarget(items, "error", "end-of-turn")?.hidden, true);
assert.equal(findJumpTarget([failed, errorRow], "error", "end-of-turn")?.hidden, false);
// An intermediate reply is hidden in the end-of-turn view; the final one is not.
const midReply = message({ message_id: "mid", end_of_turn: false }, "Let me check.");
assert.equal(findJumpTarget([reply, midReply], "reply", "end-of-turn")?.item, reply);

// Brief view: the agent replies through message_user.
const said = tool("t-said", "message_user", { text: "Done, the build is green." });
assert.deepEqual(findJumpTarget([reply, said, passed], "reply", "brief"), {
  item: said,
  hidden: false,
});
// A chat delivery the messages service refused shows in brief view, so the
// error jump reaches it there.
const refused: CoalescedItem = {
  ...tool("t-refused", "message_user", { text: "On my way." }, true),
  display: { chat_failed: true },
};
assert.deepEqual(findJumpTarget([failed, refused], "error", "brief"), {
  item: refused,
  hidden: false,
});

// What VoiceOver hears.
assert.equal(
  jumpAnnouncement("reply", { item: reply, hidden: false }),
  "Last reply: All tests pass.",
);
assert.equal(
  jumpAnnouncement("reply", { item: said, hidden: false }),
  "Last reply: Done, the build is green.",
);
assert.equal(
  jumpAnnouncement("error", { item: errorRow, hidden: false }),
  "Last error: Rate limited by the provider",
);
assert.equal(
  jumpAnnouncement("error", { item: failed, hidden: false }),
  "Last error: bash npm test, failed.",
);
assert.equal(
  jumpAnnouncement("tool", { item: passed, hidden: false }),
  "Last tool result: bash ls, done.",
);
assert.equal(
  jumpAnnouncement("tool", { item: passed, hidden: true }, false),
  "Tool results are hidden in this view. Brevity, Control+Shift+Y, shows them.",
);
assert.equal(
  jumpAnnouncement("error", { item: failed, hidden: true }, true),
  "The last error is a tool result, hidden in this view. Brevity, Command+Shift+Y, shows it.",
);
assert.equal(jumpAnnouncement("reply", null), "No replies in this conversation.");
assert.equal(jumpAnnouncement("error", null), "No errors in this conversation.");
assert.equal(jumpAnnouncement("tool", null), "No tool results in this conversation.");

console.log("✓ jumpTargets");
