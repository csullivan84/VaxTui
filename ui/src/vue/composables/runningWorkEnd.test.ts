import assert from "node:assert/strict";
import { test } from "node:test";
import { effectScope, nextTick, ref } from "vue";
import { watchRunningWorkEnd } from "./runningWorkEnd";

function harness() {
  const id = ref<string | null>("a");
  const total = ref(0);
  const working = ref(false);
  const spoken: string[] = [];
  const scope = effectScope();
  scope.run(() => watchRunningWorkEnd(id, total, working, (text) => spoken.push(text)));
  return { id, total, working, spoken, stop: () => scope.stop() };
}

test("speaks once when the last delegated work ends after the turn", async () => {
  const h = harness();
  h.total.value = 2;
  await nextTick();
  h.total.value = 1;
  await nextTick();
  assert.deepEqual(h.spoken, []);
  h.total.value = 0;
  await nextTick();
  assert.deepEqual(h.spoken, ["All running work finished."]);
  h.stop();
});

test("silent while the agent works, when the turn ends at the same time, and on a switch", async () => {
  const h = harness();
  h.total.value = 1;
  h.working.value = true;
  await nextTick();
  h.total.value = 0;
  await nextTick();
  h.total.value = 1;
  await nextTick();
  // "Agent finished" covers work that ends with the turn.
  h.total.value = 0;
  h.working.value = false;
  await nextTick();
  h.total.value = 1;
  await nextTick();
  h.id.value = "b";
  h.total.value = 0;
  await nextTick();
  assert.deepEqual(h.spoken, []);
  h.stop();
});
