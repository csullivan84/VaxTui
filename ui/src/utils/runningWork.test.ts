import assert from "node:assert/strict";
import { test } from "node:test";
import type { ConversationWithState } from "../types";
import { runningWorkCounts, runningWorkPhrase } from "./runningWork";

function conversation(
  id: string,
  parent: string | null,
  working = false,
  jobs = 0,
): ConversationWithState {
  return {
    conversation_id: id,
    parent_conversation_id: parent,
    working,
    running_background_jobs: jobs,
    created_at: "2026-01-01T00:00:00Z",
  } as ConversationWithState;
}

test("counts own tasks, subagents still running and their tasks", () => {
  const list = [
    conversation("root", null, true, 1),
    conversation("busy", "root", true),
    conversation("waiting", "root", false, 2),
    conversation("done", "root"),
    conversation("other", null, false, 4),
  ];
  assert.deepEqual(runningWorkCounts(list, "root"), { tasks: 3, subagents: 2 });
  assert.deepEqual(runningWorkCounts(list, "done"), { tasks: 0, subagents: 0 });
  assert.deepEqual(runningWorkCounts(list, "missing"), { tasks: 0, subagents: 0 });
});

test("says the counts in words, nothing when nothing runs", () => {
  assert.equal(runningWorkPhrase({ tasks: 0, subagents: 0 }), "");
  assert.equal(runningWorkPhrase({ tasks: 1, subagents: 0 }), "1 task");
  assert.equal(runningWorkPhrase({ tasks: 0, subagents: 1 }), "1 subagent");
  assert.equal(runningWorkPhrase({ tasks: 2, subagents: 3 }), "2 tasks and 3 subagents");
});
