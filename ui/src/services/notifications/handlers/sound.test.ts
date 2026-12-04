import assert from "node:assert/strict";
import { test } from "node:test";
import type { NotificationEvent } from "../../../types";
import { claimSound, SOUND_TONES, soundForEvent, soundNotificationHandler } from "./sound";

function event(type: string, outcome?: string): NotificationEvent {
  return {
    type,
    conversation_id: "c",
    timestamp: "2026-12-03T00:00:00Z",
    payload: outcome ? { outcome } : {},
  } as NotificationEvent;
}

test("a turn end's outcome picks its sound", () => {
  assert.equal(soundForEvent(event("agent_done", "done")), "done");
  assert.equal(soundForEvent(event("agent_done", "error")), "error");
  assert.equal(soundForEvent(event("agent_done", "waiting")), "waiting");
  // A server without outcomes still says done.
  assert.equal(soundForEvent(event("agent_done")), "done");
  assert.equal(soundForEvent(event("agent_error")), "error");
  assert.equal(soundForEvent(event("something_else")), null);
});

test("the sounds are short and differ in contour, not pitch alone", () => {
  const end = (kind: keyof typeof SOUND_TONES) =>
    Math.max(...SOUND_TONES[kind].map((t) => t.start + t.duration));
  for (const kind of ["done", "error", "waiting"] as const) assert.ok(end(kind) <= 0.25, kind);
  const [d1, d2] = SOUND_TONES.done;
  const [e1, e2] = SOUND_TONES.error;
  const [w1, w2] = SOUND_TONES.waiting;
  assert.ok(d2.frequency > d1.frequency, "done rises");
  assert.ok(e2.frequency < e1.frequency && e1.frequency < d1.frequency, "error falls, low");
  assert.equal(w1.frequency, w2.frequency, "waiting is a repeated tap");
});

test("one tab plays each turn end", () => {
  const store = new Map<string, string>();
  const storage = {
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => void store.set(k, v),
  };
  assert.equal(claimSound("c:1", storage), true);
  assert.equal(claimSound("c:1", storage), false);
  assert.equal(claimSound("c:2", storage), true);
});

test("a tab that cannot play yet leaves the turn end to another tab", () => {
  const store = new Map<string, string>();
  Object.assign(globalThis, {
    localStorage: {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => void store.set(k, v),
    },
    AudioContext: class {
      state = "suspended";
      resume() {
        return Promise.reject(new Error("no gesture yet"));
      }
    },
  });
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: {} });
  soundNotificationHandler(event("agent_done", "done"));
  assert.equal(store.size, 0);
});
