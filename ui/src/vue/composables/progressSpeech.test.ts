import assert from "node:assert/strict";
import { test } from "node:test";
import { effectScope, nextTick, ref } from "vue";
import { A11Y_ANNOUNCE_EVENT, type A11yAnnouncementDetail } from "../../services/a11yAnnouncer";
import { watchProgressSpeech } from "./progressSpeech";

const MIN = 60_000;

function setup(t: import("node:test").TestContext, minutes: number) {
  t.mock.timers.enable({ apis: ["Date", "setInterval"], now: 0 });
  const target = new EventTarget();
  const store = new Map<string, string>([["shelley-a11y-progress-minutes", String(minutes)]]);
  const doc = { hidden: false };
  Object.assign(globalThis, {
    window: target,
    document: doc,
    localStorage: { getItem: (k: string) => store.get(k) ?? null },
  });
  const heard: A11yAnnouncementDetail[] = [];
  target.addEventListener(A11Y_ANNOUNCE_EVENT, (e) =>
    heard.push((e as CustomEvent<A11yAnnouncementDetail>).detail),
  );
  const working = ref(false);
  const scope = effectScope();
  scope.run(() =>
    watchProgressSpeech(
      working,
      () => null,
      (turnMs) => `Still working, ${turnMs / MIN}`,
    ),
  );
  t.after(() => scope.stop());
  return { working, heard, doc, target };
}

test("off by default: nothing is said however long the turn runs", async (t) => {
  const h = setup(t, 0);
  h.working.value = true;
  await nextTick();
  t.mock.timers.tick(30 * MIN);
  assert.deepEqual(h.heard, []);
});

test("speaks after each stretch of silence, never over other speech", async (t) => {
  const h = setup(t, 2);
  h.working.value = true;
  await nextTick();
  t.mock.timers.tick(MIN);
  // Something else was said: the silence starts again.
  h.target.dispatchEvent(
    new CustomEvent(A11Y_ANNOUNCE_EVENT, {
      detail: { text: "Command finished", politeness: "polite" },
    }),
  );
  t.mock.timers.tick(MIN + 30_000);
  assert.equal(h.heard.length, 1);
  t.mock.timers.tick(30_000);
  assert.deepEqual(h.heard.slice(1), [
    { text: "Still working, 3", politeness: "polite", hold: undefined, transient: true },
  ]);
  // A hidden tab hears nothing.
  h.doc.hidden = true;
  t.mock.timers.tick(10 * MIN);
  assert.equal(h.heard.length, 2);
  h.doc.hidden = false;
  h.working.value = false;
  await nextTick();
  t.mock.timers.tick(10 * MIN);
  assert.equal(h.heard.length, 2);
});
