import assert from "node:assert/strict";
import { checkAnnouncement, checkMessage } from "./checkMessage";

const row = (text: string, failed = false) => ({
  llm_data: JSON.stringify({ Role: "assistant", Content: [{ Type: 2, Text: text }] }),
  user_data: failed ? JSON.stringify({ failed: true }) : null,
});

// A check row reads as its text; VoiceOver hears its first line, politely.
const check = row("Check: 2 figures differ.\nAnswer says $84.12; the bill says $48.12.");
assert.deepEqual(checkMessage(check), {
  text: "Check: 2 figures differ.\nAnswer says $84.12; the bill says $48.12.",
  failed: false,
});
assert.deepEqual(checkAnnouncement(check), { text: "Check: 2 figures differ.", urgent: false });

// A check that could not run is said at once.
const failed = row("Check failed: the model request timed out", true);
assert.deepEqual(checkAnnouncement(failed), {
  text: "Check failed: the model request timed out",
  urgent: true,
});

// A row with no readable text says nothing.
assert.equal(checkAnnouncement({ llm_data: null, user_data: null }), null);
