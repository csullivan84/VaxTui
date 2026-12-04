// Runs work after the current pointer press ends: a pointerup or
// pointercancel, then a task, so the click that the release dispatches lands
// first. One call waits at a time; a later one replaces it. The call is
// dropped when `key()` (say, the open conversation) has changed since it was
// asked for, because the click may have opened something else.
export function pressDeferral(target: EventTarget) {
  let pending: AbortController | null = null;

  function cancel() {
    pending?.abort();
    pending = null;
  }

  function defer(run: () => void, key: () => unknown) {
    cancel();
    const controller = new AbortController();
    pending = controller;
    const asked = key();
    const fire = () => {
      controller.abort();
      setTimeout(() => {
        if (pending !== controller) return;
        pending = null;
        if (key() === asked) run();
      });
    };
    target.addEventListener("pointerup", fire, { signal: controller.signal });
    target.addEventListener("pointercancel", fire, { signal: controller.signal });
  }

  return { defer, cancel };
}
