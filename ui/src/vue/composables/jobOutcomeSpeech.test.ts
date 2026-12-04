import assert from "node:assert/strict";
import { test } from "node:test";
import { effectScope, nextTick, ref, shallowRef } from "vue";
import type { Message, QueuedMessage } from "../../types";
import { watchJobOutcomeSpeech } from "./jobOutcomeSpeech";

const OPENED = Date.parse("2026-12-03T12:00:00Z");

function outcome(job: string, exitCode: number | null, extra: Record<string, unknown> = {}) {
  return {
    background_job_id: job,
    command: `run ${job}`,
    exit_code: exitCode,
    duration: exitCode === null ? "" : "2s",
    log_path: "/tmp/log",
    tail: "",
    ...extra,
  };
}

function row(seq: number, at: number, userData: unknown): Message {
  return {
    message_id: `m${seq}`,
    sequence_id: seq,
    type: "user",
    created_at: new Date(at).toISOString(),
    user_data: JSON.stringify(userData),
  } as unknown as Message;
}

function queued(id: string, at: number, userData: unknown): QueuedMessage {
  return { id, created_at: new Date(at).toISOString(), model: "m", user_data: userData };
}

test("speaks each job outcome that arrives after the conversation opened, once", async (t) => {
  t.mock.timers.enable({ apis: ["Date"], now: OPENED });
  const id = ref<string | null>("c1");
  const messages = shallowRef<Message[]>([]);
  const queue = shallowRef<QueuedMessage[]>([]);
  const spoken: [string, string][] = [];
  const scope = effectScope();
  scope.run(() =>
    watchJobOutcomeSpeech(id, messages, queue, (text, politeness) =>
      spoken.push([text, politeness]),
    ),
  );

  // History, recorded before opening: silent, however often it is re-applied.
  messages.value = [row(1, OPENED - 60_000, outcome("old", 1))];
  await nextTick();
  messages.value = [...messages.value];
  await nextTick();
  assert.deepEqual(spoken, []);

  // A live outcome is queued first, then recorded: one announcement.
  queue.value = [queued("q1", OPENED + 5_000, outcome("j1", 2))];
  await nextTick();
  queue.value = [];
  messages.value = [...messages.value, row(2, OPENED + 6_000, outcome("j1", 2))];
  await nextTick();
  // A check-in for a running job is not an end.
  messages.value = [
    ...messages.value,
    row(3, OPENED + 7_000, {
      background_job_id: "j2",
      background_job_check_in: true,
      command: "x",
    }),
  ];
  await nextTick();
  messages.value = [...messages.value, row(4, OPENED + 8_000, outcome("j2", 0))];
  await nextTick();
  assert.deepEqual(spoken, [
    ["Background job failed, exit 2: `run j1`", "assertive"],
    ["Background job finished, exit 0: `run j2`", "polite"],
  ]);

  // Switching away and back: what arrived meanwhile is history.
  t.mock.timers.setTime(OPENED + 60_000);
  id.value = "c2";
  await nextTick();
  messages.value = [row(5, OPENED + 30_000, outcome("j3", 0))];
  await nextTick();
  assert.equal(spoken.length, 2);
  scope.stop();
});
