import assert from "node:assert/strict";
import { test } from "node:test";
import { progressAnnouncement, spokenDuration } from "./turnProgress";

const MIN = 60_000;

test("durations read as words", () => {
  assert.equal(spokenDuration(20_000), "under a minute");
  assert.equal(spokenDuration(MIN + 59_000), "1 minute");
  assert.equal(spokenDuration(6 * MIN + 10_000), "6 minutes");
  assert.equal(spokenDuration(61 * MIN), "1 hour 1 minute");
  assert.equal(spokenDuration(125 * MIN), "2 hours 5 minutes");
  assert.equal(spokenDuration(120 * MIN), "2 hours");
});

test("says how long, what runs and what else is waited on", () => {
  assert.equal(
    progressAnnouncement({
      turnMs: 6 * MIN,
      tool: { headline: "bash: npm test", ms: 4 * MIN },
      work: { tasks: 0, subagents: 1 },
    }),
    "Still working, 6 minutes. Running bash: npm test, 4 minutes. 1 subagent running.",
  );
  assert.equal(
    progressAnnouncement({ turnMs: 2 * MIN, work: { tasks: 0, subagents: 0 } }),
    "Still working, 2 minutes.",
  );
});
