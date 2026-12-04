import assert from "node:assert/strict";
import { test } from "node:test";
import { pressDeferral } from "./pressDeferral";

const tick = () => new Promise((resolve) => setTimeout(resolve, 0));

test("runs once after the press ends, after the release's own events", async () => {
  const target = new EventTarget();
  const { defer } = pressDeferral(target);
  const ran: string[] = [];
  defer(
    () => ran.push("first"),
    () => "a",
  );
  defer(
    () => ran.push("second"),
    () => "a",
  );
  assert.equal(ran.length, 0);
  target.dispatchEvent(new Event("pointerup"));
  ran.push("click");
  await tick();
  target.dispatchEvent(new Event("pointerup"));
  await tick();
  assert.deepEqual(ran, ["click", "second"]);
});

test("a cancelled press ends it too", async () => {
  const target = new EventTarget();
  const { defer } = pressDeferral(target);
  let ran = 0;
  defer(
    () => ran++,
    () => "a",
  );
  target.dispatchEvent(new Event("pointercancel"));
  await tick();
  assert.equal(ran, 1);
});

test("dropped when the click opened something else", async () => {
  const target = new EventTarget();
  const { defer } = pressDeferral(target);
  let open = "conversation-a";
  let ran = 0;
  defer(
    () => ran++,
    () => open,
  );
  target.dispatchEvent(new Event("pointerup"));
  open = "conversation-b";
  await tick();
  assert.equal(ran, 0);
});

test("cancel drops the waiting call", async () => {
  const target = new EventTarget();
  const { defer, cancel } = pressDeferral(target);
  let ran = 0;
  defer(
    () => ran++,
    () => "a",
  );
  cancel();
  target.dispatchEvent(new Event("pointerup"));
  await tick();
  assert.equal(ran, 0);
});
