import assert from "node:assert/strict";
import { test } from "node:test";
import { effectScope, nextTick, ref } from "vue";
import { A11Y_ANNOUNCE_EVENT, type A11yAnnouncementDetail } from "../../services/a11yAnnouncer";
import { announceErrorOnce } from "./announceErrorOnce";

test("an error is spoken once while it lasts, and again after a recovery", async () => {
  const spoken: A11yAnnouncementDetail[] = [];
  const target = new EventTarget();
  Object.assign(globalThis, { window: target });
  target.addEventListener(A11Y_ANNOUNCE_EVENT, (e) =>
    spoken.push((e as CustomEvent<A11yAnnouncementDetail>).detail),
  );
  const error = ref("");
  const scope = effectScope();
  scope.run(() => announceErrorOnce(error, "Running work"));
  error.value = "Network down";
  await nextTick();
  // Each failing poll sets it again.
  error.value = "Network down";
  await nextTick();
  error.value = "Server error 500";
  await nextTick();
  // A poll succeeds, and later fails the same way.
  error.value = "";
  await nextTick();
  error.value = "Server error 500";
  await nextTick();
  assert.deepEqual(
    spoken.map((d) => [d.text, d.politeness]),
    [
      ["Running work: Network down", "assertive"],
      ["Running work: Server error 500", "assertive"],
      ["Running work: Server error 500", "assertive"],
    ],
  );
  scope.stop();
});
