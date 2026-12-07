import assert from "node:assert/strict";
import { mountVueComponent } from "../../../scripts/vue-component-test";

interface FakeModel {
  uri: { fsPath: string };
  content: string;
  versionId: number;
  disposed: boolean;
  listeners: Array<() => void>;
  getValue(): string;
  getAlternativeVersionId(): number;
  isDisposed(): boolean;
  onDidChangeContent(fn: () => void): { dispose(): void };
  dispose(): void;
  simulateEdit(next: string): void;
}

interface EditorTestHarness {
  models: Map<string, FakeModel>;
  disposedPaths: string[];
  themes: string[];
  commands: Map<number, () => void>;
  keyDownHandler: ((e: Record<string, unknown>) => void) | null;
  writes: Array<{ path: string; content: string; resolve: (res: Response) => void }>;
  editorFocusCount: number;
}

const harness: EditorTestHarness = {
  models: new Map(),
  disposedPaths: [],
  themes: [],
  commands: new Map(),
  keyDownHandler: null,
  writes: [],
  editorFocusCount: 0,
};
(globalThis as Record<string, unknown>).__weTest = harness;

const monacoStub = `
const KeyCode = { Tab: 2, KeyS: 49 };
const KeyMod = { CtrlCmd: 2048 };
export async function loadMonaco() {
  return {
    KeyCode,
    KeyMod,
    Uri: { file: (path) => ({ fsPath: path }) },
    editor: {
      setTheme(theme) { globalThis.__weTest.themes.push(theme); },
      getModel(uri) {
        const m = globalThis.__weTest.models.get(uri.fsPath);
        return m && !m.disposed ? m : null;
      },
      createModel(content, _lang, uri) {
        const model = {
          uri,
          content,
          versionId: 1,
          disposed: false,
          listeners: [],
          getValue() { return this.content; },
          getAlternativeVersionId() { return this.versionId; },
          isDisposed() { return this.disposed; },
          onDidChangeContent(fn) {
            this.listeners.push(fn);
            return { dispose: () => { this.listeners = this.listeners.filter((l) => l !== fn); } };
          },
          dispose() {
            this.disposed = true;
            globalThis.__weTest.disposedPaths.push(uri.fsPath);
          },
          simulateEdit(next) {
            this.content = next;
            this.versionId++;
            for (const fn of [...this.listeners]) fn();
          },
        };
        globalThis.__weTest.models.set(uri.fsPath, model);
        return model;
      },
      create(_el, opts) {
        globalThis.__weTest.themes.push(opts.theme);
        let currentModel = null;
        return {
          setModel(m) { currentModel = m; },
          getModel() { return currentModel; },
          saveViewState() { return null; },
          restoreViewState() {},
          updateOptions() {},
          focus() { globalThis.__weTest.editorFocusCount++; },
          getSelection() { return null; },
          addCommand(keybinding, handler) { globalThis.__weTest.commands.set(keybinding, handler); },
          onKeyDown(fn) {
            globalThis.__weTest.keyDownHandler = fn;
            return { dispose() {} };
          },
          dispose() {},
        };
      },
    },
  };
}
`;

const fixture = await mountVueComponent(
  "src/vue/components/WorkspaceEditor.vue",
  {
    cwd: "/repo-a",
    openRequest: null as { path: string; nonce: number } | null,
    active: true,
  },
  {
    moduleStubs: {
      "primevue/button": `import { h } from 'vue';
        export default { props: ['label', 'disabled'], render() {
          return h('button', { type: 'button', disabled: this.disabled }, this.label);
        } };`,
      "../../services/monaco": monacoStub,
      "../../services/api": `export const api = {
        async readFile(path) { return { content: 'initial:' + path }; },
        async writeFile() { throw new Error('raw api.writeFile must not be called'); },
      };`,
      "../../services/orderedFileWrites": `export function writeFileInOrder(path, content) {
        return new Promise((resolve) => {
          globalThis.__weTest.writes.push({ path, content, resolve });
        });
      }
      export async function waitForPendingFileWrites() {}`,
      "../../services/theme": `import { ref, readonly } from 'vue';
        const dark = globalThis.__weDarkRef = ref(false);
        export function useDarkMode() { return readonly(dark); }`,
      "../composables/screenReaderMode": `import { ref } from 'vue';
        const screenReaderMode = globalThis.__weSrRef = ref(false);
        export function useScreenReaderMode() {
          return { screenReaderMode, setScreenReaderMode: (v) => { screenReaderMode.value = v; } };
        }`,
      "../composables/monacoScreenReader": `export function monacoAccessibilitySupport() { return 'auto'; }
        export function followScreenReaderMode() { return () => {}; }`,
    },
    childStubs: {
      "Modal.vue": `import { h } from 'vue';
        export default { props: ['isOpen', 'title'], render() {
          return this.isOpen ? h('section', { role: 'dialog', 'aria-label': this.title },
            [this.$slots.default?.(), this.$slots.footer?.()]) : null;
        } };`,
    },
  },
);

async function settle() {
  for (let i = 0; i < 6; i++) await fixture.flush();
}

try {
  await settle();

  // Open two files so we can test tablist navigation and multi-model disposal
  fixture.props.openRequest = { path: "/repo-a/a.ts", nonce: 1 };
  await settle();
  fixture.props.openRequest = { path: "/repo-a/b.ts", nonce: 2 };
  await settle();

  // 1. "Ask VaxTui" button label (no "Ask Shelley")
  const buttons = [...fixture.container.querySelectorAll<HTMLButtonElement>("button")];
  assert.ok(buttons.some((b) => b.textContent?.trim() === "Ask VaxTui"));
  assert.equal(
    buttons.some((b) => b.textContent?.includes("Ask Shelley")),
    false,
  );

  // 2. Reactive theme via useDarkMode()
  assert.equal(harness.themes[0], "vs");
  (globalThis as unknown as { __weDarkRef: { value: boolean } }).__weDarkRef.value = true;
  await settle();
  assert.equal(harness.themes.at(-1), "vs-dark");

  // 3. Tab override is gated on screenReaderMode
  assert.ok(harness.keyDownHandler);
  let tabPrevented = false;
  harness.keyDownHandler({
    keyCode: 2,
    shiftKey: false,
    ctrlKey: false,
    metaKey: false,
    altKey: false,
    preventDefault: () => {
      tabPrevented = true;
    },
    stopPropagation: () => {},
  });
  assert.equal(tabPrevented, false, "Tab indents normally when screenReaderMode is off");

  (globalThis as unknown as { __weSrRef: { value: boolean } }).__weSrRef.value = true;
  harness.keyDownHandler({
    keyCode: 2,
    shiftKey: false,
    ctrlKey: false,
    metaKey: false,
    altKey: false,
    preventDefault: () => {
      tabPrevented = true;
    },
    stopPropagation: () => {},
  });
  assert.equal(tabPrevented, true, "Tab moves focus when screenReaderMode is on");

  // 4. Mid-save edit stays dirty + Cmd/Ctrl+S saves via writeFileInOrder + .sr-only ", unsaved"
  const modelB = harness.models.get("/repo-a/b.ts");
  assert.ok(modelB);
  modelB.simulateEdit("first edit");
  await settle();

  const tabs = [...fixture.container.querySelectorAll<HTMLButtonElement>('[role="tab"]')];
  assert.equal(tabs.length, 2);
  assert.equal(tabs[1].getAttribute("tabindex"), "0");
  assert.equal(tabs[0].getAttribute("tabindex"), "-1");
  assert.equal(tabs[1].querySelector(".sr-only")?.textContent, ", unsaved");
  assert.equal(tabs[1].querySelector("[aria-label='unsaved']"), null);

  // Trigger Cmd/Ctrl+S keybinding (2048 | 49 = 2097)
  const saveCmd = harness.commands.get(2048 | 49);
  assert.ok(saveCmd, "Cmd/Ctrl+S command registered");
  saveCmd();
  await settle();
  assert.equal(harness.writes.length, 1);
  assert.equal(harness.writes[0].path, "/repo-a/b.ts");
  assert.equal(harness.writes[0].content, "first edit");

  // Edit again WHILE save is in flight
  modelB.simulateEdit("mid-save edit");
  harness.writes[0].resolve(new Response(null, { status: 200 }));
  await settle();
  assert.equal(
    tabs[1].querySelector(".sr-only")?.textContent,
    ", unsaved",
    "file stays dirty after mid-save edit",
  );

  // Save again with no mid-save edit -> clears dirty
  saveCmd();
  await settle();
  assert.equal(harness.writes.length, 2);
  assert.equal(harness.writes[1].content, "mid-save edit");
  harness.writes[1].resolve(new Response(null, { status: 200 }));
  await settle();
  assert.equal(tabs[1].querySelector(".sr-only"), null, "dirty clears once latest version saves");

  // 5. Tablist arrow-key navigation with roving tabindex keeps focus on tab
  const focusCountBefore = harness.editorFocusCount;
  tabs[1].focus();
  tabs[1].dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }));
  await settle();
  assert.equal(fixture.document.activeElement, tabs[0], "ArrowLeft focuses previous tab");
  assert.equal(tabs[0].getAttribute("tabindex"), "0");
  assert.equal(tabs[1].getAttribute("tabindex"), "-1");
  assert.equal(harness.editorFocusCount, focusCountBefore, "Arrow browsing does not steal focus");

  // 6. Changing cwd disposes previously loaded Monaco models
  fixture.props.cwd = "/repo-b";
  await settle();
  assert.ok(harness.disposedPaths.includes("/repo-a/a.ts"));
  assert.ok(harness.disposedPaths.includes("/repo-a/b.ts"));
} finally {
  fixture.close();
  delete (globalThis as Record<string, unknown>).__weTest;
  delete (globalThis as Record<string, unknown>).__weDarkRef;
  delete (globalThis as Record<string, unknown>).__weSrRef;
}
console.log("WorkspaceEditor save/dirty, Cmd+S, theme, cwd cleanup, Tab, and a11y tests passed");
