import assert from "node:assert/strict";
import { backgroundModelAnnouncement, automaticBackgroundLabel } from "./backgroundModel";

// The empty choice shows what automatic resolves to, never a bare "default".
assert.equal(automaticBackgroundLabel("Claude Haiku 5.5"), "Automatic (Claude Haiku 5.5)");
assert.equal(automaticBackgroundLabel(""), "Automatic");

// What VoiceOver hears after a change.
assert.equal(
  backgroundModelAnnouncement("", "Claude Haiku 5.5"),
  "Background model: Automatic (Claude Haiku 5.5).",
);
assert.equal(
  backgroundModelAnnouncement("GPT 5.7 Luna", "Claude Haiku 5.5"),
  "Background model set to GPT 5.7 Luna.",
);

console.log("backgroundModel tests passed");
