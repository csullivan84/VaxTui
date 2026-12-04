import assert from "node:assert/strict";
import { nextTick } from "vue";

const store = new Map<string, string>();
Object.defineProperty(globalThis, "localStorage", {
  configurable: true,
  value: {
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => void store.set(k, v),
    removeItem: (k: string) => void store.delete(k),
  },
});

const { useScreenReaderMode } = await import("./screenReaderMode");
const { followScreenReaderMode, monacoAccessibilitySupport } = await import("./monacoScreenReader");

// Screen reader mode is on unless turned off, so Monaco's is "on".
assert.equal(monacoAccessibilitySupport(), "on");

const applied: string[] = [];
const stop = followScreenReaderMode({
  updateOptions: (o) => applied.push(o.accessibilitySupport),
});
const { setScreenReaderMode } = useScreenReaderMode();
setScreenReaderMode(false);
await nextTick();
assert.equal(monacoAccessibilitySupport(), "auto");
setScreenReaderMode(true);
await nextTick();
assert.deepEqual(applied, ["auto", "on"], "a live editor follows the toggle");

stop();
setScreenReaderMode(false);
await nextTick();
assert.deepEqual(applied, ["auto", "on"], "a disposed editor is left alone");

console.log("✓ monacoScreenReader");
