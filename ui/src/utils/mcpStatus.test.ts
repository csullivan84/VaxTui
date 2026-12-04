import assert from "node:assert/strict";
import { mcpStatusAnnouncement, mcpStatusLabelKey } from "./mcpStatus";

const say = (previous: string, status: string, message = "") =>
  mcpStatusAnnouncement({ server: "linear", previous, status, message });

assert.deepEqual(say("signing_in", "signed_in"), {
  text: "Signed in to linear.",
  politeness: "polite",
});
assert.deepEqual(say("signing_in", "sign_in_failed", "logging in to linear: denied"), {
  text: "Sign-in to linear failed: logging in to linear: denied",
  politeness: "assertive",
});
assert.deepEqual(say("connected", "sign_in_required"), {
  text: "linear needs sign-in again.",
  politeness: "polite",
});
assert.deepEqual(say("", "sign_in_required"), {
  text: "linear needs sign-in.",
  politeness: "polite",
});
assert.deepEqual(say("signed_in", "signed_out"), {
  text: "Signed out of linear.",
  politeness: "polite",
});
assert.deepEqual(say("connected", "failed", "connection refused"), {
  text: "Could not connect to linear: connection refused",
  politeness: "assertive",
});
assert.deepEqual(say("failed", "connected"), {
  text: "Connected to linear again.",
  politeness: "polite",
});
// Routine changes stay silent: a first connect, a connect after sign-in,
// starting a sign-in the user began, and a failure that continues.
assert.equal(say("", "connected"), null);
assert.equal(say("signed_in", "connected"), null);
assert.equal(say("sign_in_required", "signing_in"), null);
assert.equal(say("failed", "failed", "another message"), null);

assert.equal(mcpStatusLabelKey("connected"), "mcpStatusConnected");
assert.equal(mcpStatusLabelKey("sign_in_required"), "mcpLoginRequired");
assert.equal(mcpStatusLabelKey(""), "mcpStatusNotConnected");
assert.equal(mcpStatusLabelKey(undefined), "mcpStatusNotConnected");

console.log("mcpStatus tests passed");
