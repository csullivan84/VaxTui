<template>
  <section class="workspace-editor" aria-label="File editor">
    <div
      class="workspace-tabs"
      role="tablist"
      aria-label="Open files"
      @keydown="onTabListKeydown"
    >
      <div v-for="(path, idx) in tabs" :key="path" class="workspace-tab-wrap">
        <button
          :ref="(el) => setTabRef(path, el)"
          type="button"
          role="tab"
          class="workspace-tab"
          :class="{ active: path === activePath }"
          :tabindex="path === activePath || (!activePath && idx === 0) ? 0 : -1"
          :aria-selected="path === activePath"
          :title="path"
          @click="selectTab(path)"
        >
          {{ basename(path)
          }}<template v-if="dirtyPaths.has(path)"
            ><span aria-hidden="true"> •</span><span class="sr-only">, unsaved</span></template
          >
        </button>
        <button
          type="button"
          class="workspace-tab-close"
          :aria-label="`Close ${basename(path)}`"
          @click="closeTab(path)"
        >
          ×
        </button>
      </div>
      <span v-if="tabs.length === 0" class="workspace-tabs-empty">No files open</span>
    </div>

    <div class="workspace-editor-toolbar">
      <code class="workspace-editor-path">{{ activePath ? relativePath(activePath) : cwd }}</code>
      <span class="workspace-save-status" role="status" aria-live="polite">
        <template v-if="saveStatus === 'saving'">Saving…</template>
        <template v-else-if="saveStatus === 'saved'">Saved</template>
        <template v-else-if="saveStatus === 'error'">Save failed</template>
      </span>
      <label class="workspace-autosave-toggle">
        <input v-model="autosaveEnabled" type="checkbox" />
        <span>Auto-save</span>
      </label>
      <Button
        label="Save"
        size="small"
        v-aria-disabled="!activeDirty || saveStatus === 'saving'"
        @click="saveActive"
      />
      <Button
        label="Ask VaxTui"
        size="small"
        severity="secondary"
        :disabled="!activePath"
        @click="askVaxTui"
      />
    </div>

    <div class="workspace-editor-body">
      <div v-if="error" class="workspace-editor-state workspace-editor-error" role="alert">
        {{ error }}
      </div>
      <div v-else-if="loading" class="workspace-editor-state">Loading editor…</div>
      <div v-else-if="!activePath" class="workspace-editor-state workspace-editor-welcome">
        <strong>Open a file from the workspace.</strong>
        <span>Your tabs and editor position persist when VaxTui reloads.</span>
      </div>
      <div
        ref="containerRef"
        class="workspace-monaco"
        :class="{ hidden: !activePath || !!error }"
      />
    </div>

    <Modal :is-open="!!pendingClosePath" title="Unsaved changes" @close="pendingClosePath = null">
      <p>
        {{ pendingClosePath ? relativePath(pendingClosePath) : "This file" }} has unsaved changes.
      </p>
      <template #footer>
        <Button label="Cancel" text severity="secondary" @click="pendingClosePath = null" />
        <Button label="Discard changes" severity="danger" @click="discardPendingClose" />
        <Button label="Save and close" @click="saveAndClosePending" />
      </template>
    </Modal>
  </section>
</template>

<script setup lang="ts">
import { vAriaDisabled } from "../utils/ariaDisabled";
import {
  computed,
  nextTick,
  onBeforeUnmount,
  ref,
  shallowRef,
  watch,
  type ComponentPublicInstance,
} from "vue";
import type * as Monaco from "monaco-editor";
import Button from "primevue/button";
import Modal from "./Modal.vue";
import { api } from "../../services/api";
import { loadMonaco } from "../../services/monaco";
import { waitForPendingFileWrites, writeFileInOrder } from "../../services/orderedFileWrites";
import { responseDetail } from "../../services/responseDetail";
import {
  followScreenReaderMode,
  monacoAccessibilitySupport,
} from "../composables/monacoScreenReader";
import { useScreenReaderMode } from "../composables/screenReaderMode";
import { useDarkMode } from "../../services/theme";

const props = withDefaults(
  defineProps<{
    cwd: string;
    openRequest?: { path: string; nonce: number } | null;
    active?: boolean;
    autoFocusId?: string | null;
  }>(),
  { active: true, autoFocusId: null },
);
const emit = defineEmits<{
  comment: [text: string];
  saved: [path: string];
}>();

type SaveStatus = "idle" | "saving" | "saved" | "error";

const tabs = ref<string[]>([]);
const activePath = ref<string | null>(null);
const containerRef = ref<HTMLDivElement | null>(null);
const editor = shallowRef<Monaco.editor.IStandaloneCodeEditor | null>(null);
const models = new Map<string, Monaco.editor.ITextModel>();
const savedVersionIds = new Map<string, number>();
const viewStates = new Map<string, Monaco.editor.ICodeEditorViewState | null>();
const tabRefs = new Map<string, HTMLButtonElement>();
const dirtyPaths = ref(new Set<string>());
const loading = ref(false);
const error = ref<string | null>(null);
const saveStatus = ref<SaveStatus>("idle");
const autosaveEnabled = ref(false);
const pendingClosePath = ref<string | null>(null);
const activeDirty = computed(() => !!activePath.value && dirtyPaths.value.has(activePath.value));
const isDark = useDarkMode();
const { screenReaderMode } = useScreenReaderMode();
let monaco: typeof Monaco | null = null;
const saveTimers = new Map<string, number>();
let statusTimer: number | null = null;
let contentListener: Monaco.IDisposable | null = null;
let editorKeyListener: Monaco.IDisposable | null = null;
let switchingModel = false;
let suppressNextEditorFocus = false;

function setTabRef(path: string, el: Element | ComponentPublicInstance | null) {
  if (el instanceof HTMLButtonElement) tabRefs.set(path, el);
  else tabRefs.delete(path);
}

function selectTab(path: string) {
  suppressNextEditorFocus = false;
  if (activePath.value === path) {
    if (props.active && !props.autoFocusId) editor.value?.focus();
    return;
  }
  activePath.value = path;
}

function onTabListKeydown(event: KeyboardEvent) {
  const list = tabs.value;
  if (list.length === 0) return;
  if (
    event.key !== "ArrowLeft" &&
    event.key !== "ArrowRight" &&
    event.key !== "Home" &&
    event.key !== "End"
  ) {
    return;
  }
  event.preventDefault();
  const current = activePath.value ? list.indexOf(activePath.value) : 0;
  const last = list.length - 1;
  let next = current;
  if (event.key === "ArrowRight") next = current === last ? 0 : current + 1;
  else if (event.key === "ArrowLeft") next = current <= 0 ? last : current - 1;
  else if (event.key === "Home") next = 0;
  else next = last;
  const targetPath = list[next];
  suppressNextEditorFocus = true;
  activePath.value = targetPath;
  void nextTick(() => tabRefs.get(targetPath)?.focus());
}

function storageKey() {
  return `shelley.workspace.files:${props.cwd}`;
}

function basename(path: string) {
  return path.split("/").filter(Boolean).pop() || path;
}

let stopFollowingScreenReader: (() => void) | null = null;
// VoiceOver names the editor by the file in it.
function editorAriaLabel() {
  return activePath.value ? `Editing ${relativePath(activePath.value)}` : "File editor";
}
watch(activePath, () => editor.value?.updateOptions({ ariaLabel: editorAriaLabel() }));

function relativePath(path: string) {
  const root = props.cwd.replace(/\/+$/, "") + "/";
  return path.startsWith(root) ? path.slice(root.length) : path;
}

function persistTabs() {
  localStorage.setItem(
    storageKey(),
    JSON.stringify({ tabs: tabs.value, active: activePath.value }),
  );
}

function restoreTabs() {
  tabs.value = [];
  activePath.value = null;
  if (!props.cwd) return;
  const raw = localStorage.getItem(storageKey());
  if (!raw) return;
  try {
    const stored = JSON.parse(raw) as { tabs?: string[]; active?: string };
    tabs.value = Array.isArray(stored.tabs)
      ? stored.tabs.filter((path) => typeof path === "string")
      : [];
    activePath.value =
      (stored.active && tabs.value.includes(stored.active) ? stored.active : tabs.value[0]) || null;
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : "Invalid saved workspace state";
  }
}

async function ensureEditor() {
  if (editor.value || !containerRef.value) return;
  monaco = await loadMonaco();
  editor.value = monaco.editor.create(containerRef.value, {
    theme: isDark.value ? "vs-dark" : "vs",
    automaticLayout: true,
    minimap: { enabled: false },
    fontSize: 13,
    tabSize: 2,
    insertSpaces: true,
    scrollBeyondLastLine: false,
    wordWrap: "off",
    accessibilitySupport: monacoAccessibilitySupport(),
    ariaLabel: editorAriaLabel(),
  });
  stopFollowingScreenReader = followScreenReaderMode(editor.value);
  editor.value.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyS, () => {
    saveActive();
  });
  editorKeyListener = editor.value.onKeyDown((event) => {
    if (!screenReaderMode.value) return;
    if (event.keyCode !== monaco?.KeyCode.Tab) return;
    if (event.ctrlKey || event.metaKey || event.altKey) return;
    event.preventDefault();
    event.stopPropagation();
    const backward = event.shiftKey;
    queueMicrotask(() => focusAdjacentElement(backward));
  });
}

const focusableSelector =
  "a[href], button:not([disabled]), input:not([disabled]):not([type='hidden']), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex='-1'])";

function focusAdjacentElement(backward: boolean) {
  const current = document.activeElement;
  if (!(current instanceof HTMLElement)) return;
  const focusable = Array.from(document.querySelectorAll<HTMLElement>(focusableSelector)).filter(
    (element) => {
      const style = window.getComputedStyle(element);
      return (
        style.display !== "none" &&
        style.visibility !== "hidden" &&
        element.getClientRects().length > 0
      );
    },
  );
  const currentIndex = focusable.indexOf(current);
  if (currentIndex < 0) return;
  focusable[currentIndex + (backward ? -1 : 1)]?.focus();
}

function syncDirtyState(path: string, model: Monaco.editor.ITextModel) {
  const savedVersion = savedVersionIds.get(path);
  const isDirty = savedVersion !== undefined && model.getAlternativeVersionId() !== savedVersion;
  const currentlyDirty = dirtyPaths.value.has(path);
  if (isDirty === currentlyDirty) return;
  const nextDirty = new Set(dirtyPaths.value);
  if (isDirty) nextDirty.add(path);
  else nextDirty.delete(path);
  dirtyPaths.value = nextDirty;
}

async function modelFor(path: string): Promise<Monaco.editor.ITextModel> {
  const existing = models.get(path);
  if (existing) return existing;
  const cwdAtLoad = props.cwd;
  await waitForPendingFileWrites(path);
  const result = await api.readFile(path);
  if (!monaco) throw new Error("Editor is not loaded");
  const uri = monaco.Uri.file(path);
  const alreadyCreated = monaco.editor.getModel(uri);
  const model = alreadyCreated ?? monaco.editor.createModel(result.content, undefined, uri);
  if (props.cwd !== cwdAtLoad) {
    if (!alreadyCreated) model.dispose();
    return model;
  }
  models.set(path, model);
  if (!savedVersionIds.has(path)) {
    savedVersionIds.set(path, model.getAlternativeVersionId());
  }
  return model;
}

async function showActiveFile() {
  const path = activePath.value;
  if (!path) {
    editor.value?.setModel(null);
    persistTabs();
    return;
  }
  loading.value = true;
  error.value = null;
  try {
    await nextTick();
    await ensureEditor();
    if (!editor.value || activePath.value !== path) return;
    const previous = editor.value.getModel()?.uri.fsPath;
    if (previous) viewStates.set(previous, editor.value.saveViewState());
    const model = await modelFor(path);
    if (activePath.value !== path) return;
    switchingModel = true;
    editor.value.setModel(model);
    const state = viewStates.get(path);
    if (state) editor.value.restoreViewState(state);
    const shouldFocus = props.active && !props.autoFocusId && !suppressNextEditorFocus;
    suppressNextEditorFocus = false;
    if (shouldFocus) editor.value.focus();
    switchingModel = false;
    contentListener?.dispose();
    contentListener = model.onDidChangeContent(() => {
      if (switchingModel) return;
      syncDirtyState(path, model);
      if (dirtyPaths.value.has(path)) scheduleSave(path);
    });
    persistTabs();
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : `Failed to open ${path}`;
  } finally {
    if (activePath.value === path) loading.value = false;
  }
}

function openFile(path: string) {
  if (!path) return;
  suppressNextEditorFocus = false;
  if (!tabs.value.includes(path)) tabs.value = [...tabs.value, path];
  activePath.value = path;
}

function scheduleSave(path: string) {
  if (!autosaveEnabled.value) return;
  const existing = saveTimers.get(path);
  if (existing) window.clearTimeout(existing);
  saveTimers.set(
    path,
    window.setTimeout(() => {
      saveTimers.delete(path);
      void save(path);
    }, 500),
  );
}

function saveActive() {
  if (activePath.value) void save(activePath.value);
}

async function save(path: string) {
  const timer = saveTimers.get(path);
  if (timer) {
    window.clearTimeout(timer);
    saveTimers.delete(path);
  }
  const model = models.get(path);
  if (!model || !dirtyPaths.value.has(path)) return;
  const versionAtSave = model.getAlternativeVersionId();
  const content = model.getValue();
  saveStatus.value = "saving";
  try {
    const response = await writeFileInOrder(path, content);
    if (!response.ok) {
      throw new Error(await responseDetail(response));
    }
    savedVersionIds.set(path, versionAtSave);
    if (models.get(path) === model && !model.isDisposed()) {
      syncDirtyState(path, model);
    } else {
      const nextDirty = new Set(dirtyPaths.value);
      nextDirty.delete(path);
      dirtyPaths.value = nextDirty;
    }
    saveStatus.value = "saved";
    emit("saved", path);
    if (statusTimer) window.clearTimeout(statusTimer);
    statusTimer = window.setTimeout(() => (saveStatus.value = "idle"), 1800);
  } catch (cause) {
    saveStatus.value = "error";
    error.value = cause instanceof Error ? cause.message : `Failed to save ${path}`;
  }
}

async function closeTab(path: string) {
  if (autosaveEnabled.value) await save(path);
  if (dirtyPaths.value.has(path)) {
    pendingClosePath.value = path;
    return;
  }
  finishCloseTab(path);
}

function finishCloseTab(path: string) {
  const index = tabs.value.indexOf(path);
  tabs.value = tabs.value.filter((tab) => tab !== path);
  if (activePath.value === path) {
    activePath.value = tabs.value[Math.min(index, tabs.value.length - 1)] || null;
  }
  viewStates.delete(path);
  savedVersionIds.delete(path);
  models.get(path)?.dispose();
  models.delete(path);
  persistTabs();
}

function disposeAllModels() {
  for (const timer of saveTimers.values()) window.clearTimeout(timer);
  saveTimers.clear();
  contentListener?.dispose();
  contentListener = null;
  editor.value?.setModel(null);
  for (const model of models.values()) model.dispose();
  models.clear();
  savedVersionIds.clear();
  viewStates.clear();
  dirtyPaths.value = new Set();
}

async function saveAndClosePending() {
  const path = pendingClosePath.value;
  if (!path) return;
  await save(path);
  if (dirtyPaths.value.has(path)) return;
  pendingClosePath.value = null;
  finishCloseTab(path);
}

function discardPendingClose() {
  const path = pendingClosePath.value;
  if (!path) return;
  const nextDirty = new Set(dirtyPaths.value);
  nextDirty.delete(path);
  dirtyPaths.value = nextDirty;
  pendingClosePath.value = null;
  finishCloseTab(path);
}

function askVaxTui() {
  if (!activePath.value || !editor.value) return;
  const model = editor.value.getModel();
  const selection = editor.value.getSelection();
  if (!model || !selection) return;
  const selected = model.getValueInRange(selection).trim();
  const start = selection.startLineNumber;
  const end = selection.endLineNumber;
  const reference = `${relativePath(activePath.value)}#L${start}${end === start ? "" : `-L${end}`}`;
  const body = selected ? `\n\n\`\`\`\n${selected}\n\`\`\`` : "";
  emit("comment", `Please look at ${reference}.${body}`);
}

watch(isDark, (dark) => {
  monaco?.editor.setTheme(dark ? "vs-dark" : "vs");
});

watch(
  () => props.cwd,
  (nextCwd, prevCwd) => {
    if (prevCwd !== undefined && prevCwd !== nextCwd) {
      if (autosaveEnabled.value) {
        for (const path of dirtyPaths.value) void save(path);
      }
      disposeAllModels();
    }
    restoreTabs();
    void showActiveFile();
  },
  { immediate: true },
);
watch(activePath, () => void showActiveFile());
watch(
  () => props.openRequest,
  (request) => {
    if (request?.path) openFile(request.path);
  },
  { deep: false },
);

onBeforeUnmount(() => {
  for (const timer of saveTimers.values()) window.clearTimeout(timer);
  saveTimers.clear();
  if (statusTimer) window.clearTimeout(statusTimer);
  if (autosaveEnabled.value) {
    for (const path of dirtyPaths.value) void save(path);
  }
  editorKeyListener?.dispose();
  editorKeyListener = null;
  stopFollowingScreenReader?.();
  disposeAllModels();
  editor.value?.dispose();
});
</script>

<style scoped>
.workspace-editor {
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--bg-primary);
}

.workspace-tabs {
  min-height: 2.25rem;
  display: flex;
  overflow-x: auto;
  border-bottom: 1px solid var(--border);
  background: var(--bg-secondary);
}

.workspace-tab-wrap {
  display: flex;
  flex: 0 0 auto;
  border-right: 1px solid var(--border);
}

.workspace-tab,
.workspace-tab-close {
  border: 0;
  background: transparent;
  color: var(--text-secondary);
}

.workspace-tab {
  padding: 0.55rem 0.35rem 0.55rem 0.75rem;
}

.workspace-tab.active {
  background: var(--bg-primary);
  color: var(--text-primary);
}

.workspace-tab-close {
  padding: 0.45rem 0.55rem 0.45rem 0.25rem;
  cursor: pointer;
}

.workspace-tabs-empty {
  padding: 0.55rem 0.75rem;
  color: var(--text-tertiary);
  font-size: 0.8rem;
}

.workspace-editor-toolbar {
  min-height: 2.65rem;
  display: flex;
  align-items: center;
  gap: 0.65rem;
  padding: 0.35rem 0.65rem;
  border-bottom: 1px solid var(--border);
}

.workspace-editor-path {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-secondary);
}

.workspace-save-status {
  min-width: 4.5rem;
  color: var(--text-tertiary);
  font-size: 0.8rem;
  text-align: right;
}

.workspace-autosave-toggle {
  display: inline-flex;
  align-items: center;
  gap: 0.35rem;
  color: var(--text-secondary);
  font-size: 0.8rem;
  white-space: nowrap;
}

.workspace-editor-body {
  min-height: 0;
  flex: 1;
  position: relative;
}

.workspace-monaco {
  position: absolute;
  inset: 0;
}

.workspace-monaco.hidden {
  visibility: hidden;
}

.workspace-editor-state {
  position: absolute;
  inset: 0;
  z-index: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-direction: column;
  gap: 0.5rem;
  padding: 2rem;
  color: var(--text-secondary);
  text-align: center;
}

.workspace-editor-error {
  color: var(--error-text);
}
</style>
