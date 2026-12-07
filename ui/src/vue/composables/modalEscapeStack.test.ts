import assert from "node:assert/strict";
import { JSDOM } from "jsdom";

const dom = new JSDOM("<body></body>", { url: "http://localhost/", pretendToBeVisual: true });
for (const name of [
  "window",
  "document",
  "Node",
  "Element",
  "HTMLElement",
  "KeyboardEvent",
]) {
  Object.defineProperty(globalThis, name, {
    configurable: true,
    writable: true,
    value: name === "window" ? dom.window : Reflect.get(dom.window, name),
  });
}

// Run requestAnimationFrame callbacks deterministically without sleeps.
const pendingFrames: FrameRequestCallback[] = [];
dom.window.requestAnimationFrame = (cb: FrameRequestCallback) => {
  pendingFrames.push(cb);
  return pendingFrames.length;
};
function flushFrames() {
  while (pendingFrames.length > 0) {
    const cb = pendingFrames.shift()!;
    cb(0);
  }
}

const {
  pushModalEscape,
  popModalEscape,
  isTopModal,
  getFocusableElements,
  trapFocusOnTab,
} = await import("./modalEscapeStack");

function escapeEvent() {
  return new dom.window.KeyboardEvent("keydown", {
    key: "Escape",
    bubbles: true,
    cancelable: true,
  });
}

// 1. Stacked Escape closes only the topmost modal and restores opener focus.
{
  const opener = document.createElement("button");
  document.body.appendChild(opener);
  opener.focus();

  const events: string[] = [];
  const closeOuter = () => {
    events.push("outer");
    popModalEscape(closeOuter);
  };
  const closeInner = () => {
    events.push("inner");
    popModalEscape(closeInner);
  };

  pushModalEscape(closeOuter);
  const innerOpener = document.createElement("button");
  document.body.appendChild(innerOpener);
  innerOpener.focus();
  pushModalEscape(closeInner);

  assert.equal(isTopModal(closeInner), true, "inner modal is on top");
  assert.equal(isTopModal(closeOuter), false, "outer modal is covered");

  // First Escape closes only inner.
  document.dispatchEvent(escapeEvent());
  assert.deepEqual(events, ["inner"], "first Escape closes only topmost modal");
  assert.equal(isTopModal(closeOuter), true, "outer modal becomes top after inner pops");

  // Focus was moved away by nothing -> innerOpener gets focus back.
  innerOpener.blur();
  flushFrames();
  assert.equal(document.activeElement, innerOpener, "focus restores to inner opener");

  // Second Escape closes outer.
  document.dispatchEvent(escapeEvent());
  assert.deepEqual(events, ["inner", "outer"], "second Escape closes outer modal");
  innerOpener.remove();
  flushFrames();
  assert.equal(document.activeElement, opener, "focus restores to outer opener");
  opener.remove();
}

// 2. shouldHandle=false leaves Escape untouched (e.g. Monaco find widget open).
{
  let findOpen = true;
  let closed = false;
  const close = () => {
    closed = true;
    popModalEscape(close);
  };
  pushModalEscape(close, { shouldHandle: () => !findOpen });

  const ev1 = escapeEvent();
  document.dispatchEvent(ev1);
  assert.equal(closed, false, "modal stays open while shouldHandle returns false");
  assert.equal(ev1.defaultPrevented, false, "Escape event is not prevented when delegated");

  findOpen = false;
  const ev2 = escapeEvent();
  document.dispatchEvent(ev2);
  assert.equal(closed, true, "modal closes once shouldHandle returns true");
  assert.equal(ev2.defaultPrevented, true, "Escape event is consumed when handled");
}

// 3. trapFocusOnTab cycles Tab and Shift+Tab inside a dialog container.
{
  const dialog = document.createElement("div");
  dialog.tabIndex = -1;
  const first = document.createElement("button");
  const hidden = document.createElement("button");
  hidden.style.display = "none";
  const disabled = document.createElement("button");
  disabled.disabled = true;
  const last = document.createElement("input");
  dialog.append(first, hidden, disabled, last);
  document.body.appendChild(dialog);

  const focusables = getFocusableElements(dialog);
  assert.deepEqual(focusables, [first, last], "skips hidden and disabled elements");

  last.focus();
  const tabForward = new dom.window.KeyboardEvent("keydown", {
    key: "Tab",
    bubbles: true,
    cancelable: true,
  });
  trapFocusOnTab(dialog, tabForward);
  assert.equal(tabForward.defaultPrevented, true, "Tab from last element wraps");
  assert.equal(document.activeElement, first, "Tab wraps to first focusable");

  const tabBackward = new dom.window.KeyboardEvent("keydown", {
    key: "Tab",
    shiftKey: true,
    bubbles: true,
    cancelable: true,
  });
  trapFocusOnTab(dialog, tabBackward);
  assert.equal(tabBackward.defaultPrevented, true, "Shift+Tab from first element wraps");
  assert.equal(document.activeElement, last, "Shift+Tab wraps to last focusable");
  dialog.remove();
}

// 4. popModalEscape does not steal focus if closing intentionally moved focus elsewhere.
{
  const opener = document.createElement("button");
  const destination = document.createElement("button");
  document.body.append(opener, destination);
  opener.focus();

  const dialog = document.createElement("div");
  document.body.appendChild(dialog);
  const close = () => popModalEscape(close);
  pushModalEscape(close, { container: () => dialog });

  destination.focus();
  popModalEscape(close);
  flushFrames();
  assert.equal(
    document.activeElement,
    destination,
    "focus stays on intentional destination outside closed dialog",
  );
  opener.remove();
  destination.remove();
  dialog.remove();
}

console.log("✓ modalEscapeStack tests passed");
