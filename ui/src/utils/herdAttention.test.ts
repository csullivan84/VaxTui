import assert from "node:assert/strict";
import {
  conversationStateWords,
  herdAttentionAnnouncement,
  herdMemberStateText,
  herdsLinkLabel,
} from "./herdAttention";

const item = { herd_id: "h", herd_name: "Auth", member_id: "m", label: "tests" };

assert.deepEqual(herdAttentionAnnouncement({ ...item, kind: "exited", exit_code: 1 }), {
  text: "Herd Auth: tests exited, code 1",
  politeness: "assertive",
});
assert.deepEqual(herdAttentionAnnouncement({ ...item, kind: "exited", exit_code: 0 }), {
  text: "Herd Auth: tests exited, code 0",
  politeness: "polite",
});
assert.deepEqual(herdAttentionAnnouncement({ ...item, kind: "waiting" }), {
  text: "Herd Auth: tests is waiting for input",
  politeness: "polite",
});
assert.deepEqual(herdAttentionAnnouncement({ ...item, kind: "needs_user" }), {
  text: "Herd Auth: tests needs you",
  politeness: "polite",
});

// Plain words, never the API's tokens.
const member = { process_state: "running", attention_state: "unknown" };
assert.equal(herdMemberStateText(member), "running");
assert.equal(
  herdMemberStateText({ ...member, attention_state: "needs_user" }),
  "running, needs you",
);
assert.equal(herdMemberStateText({ ...member, attention_state: "working" }), "running, working");
assert.equal(
  herdMemberStateText({ ...member, attention_mark: "waiting", attention_state: "quiet" }),
  "running, waiting for input, quiet",
);
assert.equal(
  herdMemberStateText({
    process_state: "missing",
    attention_state: "unknown",
    attention_mark: "exited",
    exit_code: 2,
  }),
  "exited, code 2",
);
assert.equal(
  herdMemberStateText({
    process_state: "missing",
    attention_state: "needs_user",
    attention_mark: "needs_user",
  }),
  "not running, needs you",
);
assert.equal(
  herdMemberStateText({ process_state: "closed", attention_state: "quiet" }),
  "closed, quiet",
);

assert.equal(herdsLinkLabel(0), "Herds");
assert.equal(herdsLinkLabel(1), "Herds, 1 needs attention");
assert.equal(herdsLinkLabel(3), "Herds, 3 need attention");

assert.equal(conversationStateWords("needs_user"), "waiting for you");
assert.equal(conversationStateWords("working"), "working");
assert.equal(conversationStateWords("unknown"), "in an unknown state");

console.log("herdAttention tests passed");
