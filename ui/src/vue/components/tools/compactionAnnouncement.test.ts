import assert from "node:assert/strict";
import { compactionAnnouncement } from "./compactionAnnouncement";

assert.equal(
  compactionAnnouncement(
    "compact",
    "Compacted: 2 collapsed, 3 trimmed; history ~120000 -> ~40000 tokens.",
    false,
  ),
  "Context compacted: 2 collapsed, 3 trimmed, about 120,000 to 40,000 tokens.",
);
// Upstream 90beebe3's skip result, should it be ported.
assert.equal(
  compactionAnnouncement("compact", "Skipped; history ~9000 -> ~9000 tokens.", false),
  "Compaction skipped, about 9,000 tokens.",
);
assert.equal(compactionAnnouncement("compact", "something new", false), "Context compacted.");
assert.equal(
  compactionAnnouncement("compact", "the conversation is being stopped", true),
  "Compaction failed.",
);
// Listing the context is routine and stays silent.
assert.equal(compactionAnnouncement("index", "1. user message ...", false), null);
assert.equal(compactionAnnouncement(undefined, "", false), null);

console.log("compactionAnnouncement tests passed");
