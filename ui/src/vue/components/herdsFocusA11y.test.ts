import assert from "node:assert/strict";
import { mountVueComponent } from "../../../scripts/vue-component-test";

const originalFetch = globalThis.fetch;
const requests: Array<{ url: string; method: string }> = [];
const herd = {
  id: "herd-1",
  name: "Release pack",
  notes: "",
  default_cwd: "/src",
  default_command: "bash",
  lifecycle: "active",
  updated_at: "2026-01-01T00:00:00Z",
  summary: { total: 2, open: 1, closed: 1, missing: 0, working: 0, needs_user: 0, attention: 0 },
  members: [
    {
      id: "m1",
      herd_id: "herd-1",
      terminal_id: "term-1",
      conversation_id: null,
      label: "api",
      sort_order: 1,
      recipe: { command: "go run .", cwd: "/src", env: {} },
      desired_state: "open",
      process_state: "running",
      attention_state: "quiet",
      command: "go run .",
      cwd: "/src",
    },
    {
      id: "m2",
      herd_id: "herd-1",
      terminal_id: null,
      conversation_id: "c1",
      label: "worker",
      sort_order: 2,
      recipe: { command: "make work", cwd: "/src", env: {} },
      desired_state: "closed",
      process_state: "closed",
      attention_state: "quiet",
      command: "make work",
      cwd: "/src",
    },
  ],
};

globalThis.fetch = async (input, init) => {
  const url = String(input);
  requests.push({ url, method: init?.method ?? "GET" });
  if (url === "/api/herds/herd-1") {
    return new Response(JSON.stringify(herd), {
      headers: { "Content-Type": "application/json" },
    });
  }
  throw new Error(`Unexpected request: ${url}`);
};

const herdsHarness: { focusCount: number; escape: (() => void) | null } = {
  focusCount: 0,
  escape: null,
};
(globalThis as Record<string, unknown>).__herdsTest = {
  onFocus: () => {
    herdsHarness.focusCount++;
  },
  setEscape: (fn: () => void) => {
    herdsHarness.escape = fn;
  },
};

const fixture = await mountVueComponent(
  "src/vue/components/HerdsPage.vue",
  { herdId: "herd-1", conversations: [] },
  {
    moduleStubs: {
      "primevue/button": `import { h } from 'vue';
        export default { props: ['label', 'disabled'], render() {
          return h('button', { type: 'button', disabled: this.disabled }, this.label);
        } };`,
    },
    childStubs: {
      "Modal.vue": `import { h } from 'vue';
        export default { props: ['isOpen', 'title'], render() {
          return this.isOpen ? h('section', { role: 'dialog', 'aria-label': this.title },
            [this.$slots.default?.(), this.$slots.footer?.()]) : null;
        } };`,
      "TerminalInstance.vue": `import { h, onMounted } from 'vue';
        export default {
          props: ['term', 'isVisible', 'isDark'],
          emits: ['register', 'unregister', 'attached', 'escape', 'status-change'],
          setup(props, { emit }) {
            onMounted(() => {
              const fakeXterm = { focus: () => globalThis.__herdsTest.onFocus() };
              emit('register', props.term.id, fakeXterm, () => {});
              globalThis.__herdsTest.setEscape(() => emit('escape'));
            });
            return () => h('div', { class: 'fake-terminal' });
          },
        };`,
    },
  },
);

async function settle() {
  for (let i = 0; i < 4; i++) await fixture.flush();
}

try {
  await settle();

  // Landmark structure: section with h1 (no nested <main>)
  const page = fixture.container.querySelector(".herds-page");
  assert.equal(page?.tagName, "SECTION");
  assert.equal(fixture.container.querySelectorAll("main").length, 0);
  assert.equal(page?.querySelector("h1")?.textContent?.trim(), "Release pack");

  // No redundant tabindex="0" on role="list"
  const list = fixture.container.querySelector('[role="list"]');
  assert.ok(list);
  assert.equal(list.getAttribute("tabindex"), null);

  // Member-scoped aria-labels on per-member action buttons
  assert.ok(fixture.container.querySelector('button[aria-label="Focus api"]'));
  assert.ok(fixture.container.querySelector('button[aria-label="Detach api"]'));
  assert.ok(fixture.container.querySelector('button[aria-label="Close api"]'));
  assert.ok(fixture.container.querySelector('button[aria-label="Link conversation for api"]'));
  assert.ok(fixture.container.querySelector('button[aria-label="Open worker"]'));
  assert.ok(fixture.container.querySelector('button[aria-label="Repair recipe for worker"]'));
  assert.ok(fixture.container.querySelector('button[aria-label="Remove worker"]'));
  assert.ok(fixture.container.querySelector('button[aria-label="Change conversation for worker"]'));

  // ArrowDown / ArrowUp move DOM focus to selected member button
  const memberButtons = [
    ...fixture.container.querySelectorAll<HTMLButtonElement>(".herds-member-select"),
  ];
  assert.equal(memberButtons.length, 2);
  memberButtons[0].focus();
  page.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
  await settle();
  assert.equal(fixture.document.activeElement, memberButtons[1]);

  // Modifier keys (Cmd+F / Ctrl+D) must not trigger shortcuts
  page.dispatchEvent(
    new KeyboardEvent("keydown", { key: "f", metaKey: true, bubbles: true }),
  );
  page.dispatchEvent(
    new KeyboardEvent("keydown", { key: "d", ctrlKey: true, bubbles: true }),
  );
  await settle();
  assert.equal(herdsHarness.focusCount, 0);
  assert.equal(requests.filter((r) => r.url.includes("/detach")).length, 0);

  // ArrowUp moves focus back to first member
  page.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowUp", bubbles: true }));
  await settle();
  assert.equal(fixture.document.activeElement, memberButtons[0]);

  // Open dialog guards page shortcuts
  const fakeDialog = fixture.document.createElement("div");
  fakeDialog.setAttribute("role", "dialog");
  fixture.document.body.append(fakeDialog);
  page.dispatchEvent(new KeyboardEvent("keydown", { key: "f", bubbles: true }));
  await settle();
  assert.equal(herdsHarness.focusCount, 0, "shortcut ignored while dialog is open");
  fakeDialog.remove();

  // Focusing member wires @register and calls xterm.focus()
  page.dispatchEvent(new KeyboardEvent("keydown", { key: "f", bubbles: true }));
  await settle();
  assert.equal(herdsHarness.focusCount, 1, "xterm.focus() called when terminal registers");

  // Re-pressing focus calls xterm.focus() on already-attached terminal
  const focusBtn = fixture.container.querySelector<HTMLButtonElement>(
    'button[aria-label="Focus api"]',
  );
  assert.ok(focusBtn);
  focusBtn.click();
  await settle();
  assert.equal(herdsHarness.focusCount, 2, "xterm.focus() called on repeat focus");

  // @escape returns focus to Focus terminal button
  assert.ok(herdsHarness.escape);
  herdsHarness.escape();
  await settle();
  const focusTerminalBtn = [
    ...fixture.container.querySelectorAll<HTMLButtonElement>("button"),
  ].find((b) => b.textContent?.trim() === "Focus terminal");
  assert.ok(focusTerminalBtn);
  assert.equal(fixture.document.activeElement, focusTerminalBtn);
} finally {
  fixture.close();
  delete (globalThis as Record<string, unknown>).__herdsTest;
  globalThis.fetch = originalFetch;
}
console.log("HerdsPage focus, escape, shortcut guards, landmark, and labels passed");
