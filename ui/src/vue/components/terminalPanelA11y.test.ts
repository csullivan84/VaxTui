import assert from "node:assert/strict";
import { mountVueComponent } from "../../../scripts/vue-component-test";

const xtermFocusLog: string[] = [];
const terminalDarkProps: boolean[] = [];

(globalThis as Record<string, unknown>).__tpTest = {
  onFocus: (id: string) => xtermFocusLog.push(id),
  onDark: (dark: boolean) => terminalDarkProps.push(dark),
};

const originalRaf = globalThis.requestAnimationFrame;
globalThis.requestAnimationFrame = ((cb: FrameRequestCallback) => {
  cb(0);
  return 0;
}) as typeof requestAnimationFrame;

const fixture = await mountVueComponent(
  "src/vue/components/TerminalPanel.vue",
  {
    terminals: [
      {
        id: "t1",
        command: "bash",
        closeOnExit: false,
        cwd: "/src",
        createdAt: new Date(),
        conversationId: "c1",
        termId: "srv-1",
      },
      {
        id: "t2",
        command: "htop",
        closeOnExit: false,
        cwd: "/src",
        createdAt: new Date(),
        conversationId: "c1",
        termId: "srv-2",
      },
    ],
    conversationId: "c1",
    canInsertIntoInput: true,
    active: true,
  },
  {
    moduleStubs: {
      "../../services/theme": `import { ref, readonly } from 'vue';
        const dark = globalThis.__tpDarkRef = ref(false);
        export function useDarkMode() { return readonly(dark); }`,
    },
    childStubs: {
      "TerminalInstance.vue": `import { h, onMounted, watch } from 'vue';
        export default {
          props: ['term', 'isVisible', 'isDark'],
          emits: ['register', 'unregister', 'status-change', 'attached'],
          setup(props, { emit }) {
            onMounted(() => {
              emit('register', props.term.id, { focus: () => globalThis.__tpTest.onFocus(props.term.id) }, () => {});
              emit('status-change', props.term.id, 'running', null);
              globalThis.__tpTest.onDark(props.isDark);
            });
            watch(() => props.isDark, (v) => globalThis.__tpTest.onDark(v));
            return () => h('div', { 'data-stub-term': props.term.id, 'data-visible': String(props.isVisible) });
          },
        };`,
    },
  },
);

try {
  await fixture.flush();

  // 1. Pin/Unpin is outside role="tab" and keyboard focusable (no tabindex="-1")
  const tabs = [...fixture.container.querySelectorAll<HTMLElement>('[role="tab"]')];
  assert.equal(tabs.length, 2);
  for (const tab of tabs) {
    assert.equal(
      tab.querySelector(".terminal-panel-tab-pin"),
      null,
      "Pin button must not live inside role=tab",
    );
  }
  const pinBtn = fixture.container.querySelector<HTMLButtonElement>(".terminal-panel-tab-pin");
  assert.ok(pinBtn, "Pin button is rendered in toolbar");
  assert.notEqual(pinBtn.getAttribute("tabindex"), "-1", "Pin button is keyboard focusable");
  assert.equal(pinBtn.getAttribute("aria-label"), "Unpin to show in all conversations");

  // 2. ArrowLeft/ArrowRight/Home/End keep focus on tabs and do NOT focus xterm
  xtermFocusLog.length = 0;
  tabs[1].focus();
  tabs[1].dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }));
  await fixture.flush();
  assert.equal(fixture.document.activeElement, tabs[0], "ArrowLeft keeps focus on first tab");
  assert.equal(xtermFocusLog.length, 0, "ArrowLeft must not steal focus into xterm");

  tabs[0].dispatchEvent(new KeyboardEvent("keydown", { key: "End", bubbles: true }));
  await fixture.flush();
  assert.equal(fixture.document.activeElement, tabs[1], "End keeps focus on last tab");
  assert.equal(xtermFocusLog.length, 0, "End must not steal focus into xterm");

  tabs[1].dispatchEvent(new KeyboardEvent("keydown", { key: "Home", bubbles: true }));
  await fixture.flush();
  assert.equal(fixture.document.activeElement, tabs[0], "Home keeps focus on first tab");
  assert.equal(xtermFocusLog.length, 0, "Home must not steal focus into xterm");

  // Enter focuses xterm
  tabs[0].dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
  await fixture.flush();
  assert.deepEqual(xtermFocusLog, ["t1"], "Enter focuses xterm");

  // Control+Shift+digit jumps to that tab; Shift makes the key "@" or "!".
  const chord = (key: string, code: string) =>
    window.dispatchEvent(
      new KeyboardEvent("keydown", { key, code, ctrlKey: true, shiftKey: true, bubbles: true }),
    );
  chord("@", "Digit2");
  await fixture.flush();
  assert.equal(
    tabs[1].getAttribute("aria-selected"),
    "true",
    "Control+Shift+2 selects the second tab",
  );
  chord("!", "Digit1");
  await fixture.flush();
  assert.equal(
    tabs[0].getAttribute("aria-selected"),
    "true",
    "Control+Shift+1 selects the first tab",
  );

  // 3. Command history dialog focus management: open moves focus in, Escape closes & restores focus
  const historyBtn = fixture.container.querySelector<HTMLButtonElement>(
    'button[aria-label="Command history"]',
  );
  assert.ok(historyBtn);
  historyBtn.focus();
  historyBtn.click();
  await fixture.flush();
  const dialog = fixture.container.querySelector<HTMLElement>(
    '[role="dialog"][aria-label="Terminal command history"]',
  );
  assert.ok(dialog, "History dialog opens");
  assert.ok(
    dialog.contains(fixture.document.activeElement),
    "Focus moves inside history dialog on open",
  );
  dialog.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
  await fixture.flush();
  assert.equal(
    fixture.container.querySelector('[role="dialog"]'),
    null,
    "Escape closes history dialog",
  );
  assert.equal(
    fixture.document.activeElement,
    historyBtn,
    "Focus restores to Command history trigger button",
  );

  // 4. Reactive dark mode via useDarkMode()
  assert.equal(terminalDarkProps.includes(false), true);
  (globalThis as unknown as { __tpDarkRef: { value: boolean } }).__tpDarkRef.value = true;
  await fixture.flush();
  assert.equal(terminalDarkProps.includes(true), true, "Dark mode updates reactively");
} finally {
  fixture.close();
  delete (globalThis as Record<string, unknown>).__tpTest;
  delete (globalThis as Record<string, unknown>).__tpDarkRef;
  globalThis.requestAnimationFrame = originalRaf;
}
console.log("TerminalPanel tablist focus, pin a11y, history dialog, and theme tests passed");
