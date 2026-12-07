<template>
  <aside class="workspace-navigator" aria-label="Workspace files">
    <div
      class="workspace-nav-tabs"
      role="tablist"
      aria-label="Workspace navigation view"
      @keydown="onNavTabKeydown"
    >
      <button
        id="workspace-nav-tab-files"
        ref="filesTabRef"
        type="button"
        role="tab"
        :tabindex="view === 'files' ? 0 : -1"
        :aria-selected="view === 'files'"
        aria-controls="workspace-nav-panel-files"
        :class="{ active: view === 'files' }"
        @click="view = 'files'"
      >
        Files
      </button>
      <button
        id="workspace-nav-tab-history"
        ref="historyTabRef"
        type="button"
        role="tab"
        :tabindex="view === 'history' ? 0 : -1"
        :aria-selected="view === 'history'"
        aria-controls="workspace-nav-panel-history"
        :class="{ active: view === 'history' }"
        @click="view = 'history'"
      >
        History
      </button>
    </div>

    <div
      v-if="view === 'files'"
      id="workspace-nav-panel-files"
      role="tabpanel"
      aria-labelledby="workspace-nav-tab-files"
      class="workspace-nav-panel"
    >
      <label class="sr-only" for="workspace-file-filter">Filter workspace files</label>
      <input
        id="workspace-file-filter"
        v-model="query"
        class="workspace-file-filter"
        type="search"
        placeholder="Filter files…"
        spellcheck="false"
      />
      <div v-if="filesError" class="workspace-nav-state error" role="alert">{{ filesError }}</div>
      <div v-else-if="filesLoading" class="workspace-nav-state">Loading files…</div>
      <ul v-else class="workspace-file-list" aria-label="Files">
        <li v-for="file in files" :key="file.path">
          <button
            type="button"
            class="workspace-file-row"
            :title="file.path"
            @click="emit('open-file', absolutePath(file.path))"
          >
            <span class="workspace-file-name">{{ file.path }}</span>
            <template v-if="gitStatus[file.path]">
              <span class="workspace-file-status" aria-hidden="true">
                {{ statusLetter(gitStatus[file.path]) }}
              </span>
              <span class="sr-only">, {{ gitStatus[file.path] }}</span>
            </template>
          </button>
        </li>
        <li v-if="files.length === 0" class="workspace-nav-state">No matching files.</li>
      </ul>
      <p v-if="filesTruncated" class="workspace-nav-note">Showing the first 500 matches.</p>
    </div>

    <div
      v-else
      id="workspace-nav-panel-history"
      role="tabpanel"
      aria-labelledby="workspace-nav-tab-history"
      class="workspace-nav-panel"
    >
      <div v-if="historyError" class="workspace-nav-state error" role="alert">
        {{ historyError }}
      </div>
      <div v-else-if="historyLoading" class="workspace-nav-state">Loading history…</div>
      <div v-else-if="!gitAvailable" class="workspace-nav-state">
        This folder is not a Git repository.
      </div>
      <div v-else class="workspace-history-wrap">
        <table class="workspace-history-table">
          <caption class="sr-only">
            Git commit index
          </caption>
          <thead>
            <tr>
              <th scope="col">Commit</th>
              <th scope="col">Message</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="commit in commits"
              :key="commit.hash"
              :class="{ selected: selectedCommit === commit.hash }"
            >
              <td>
                <button type="button" @click="selectCommit(commit.hash)">
                  {{ commit.shortHash }}
                </button>
              </td>
              <td>
                <button type="button" @click="selectCommit(commit.hash)">
                  <span>{{ commit.subject }}</span>
                  <small>{{ commit.author }}</small>
                </button>
              </td>
            </tr>
          </tbody>
        </table>
        <section
          v-if="commitDetail"
          ref="commitDetailRef"
          tabindex="-1"
          class="workspace-commit-detail"
          aria-label="Commit files"
        >
          <strong>{{ commitDetail.subject }}</strong>
          <button
            v-for="file in commitDetail.files"
            :key="file.path"
            type="button"
            @click="emit('open-file', absolutePath(file.path))"
          >
            <span>{{ file.path }}</span>
            <small>+{{ file.additions }} −{{ file.deletions }}</small>
          </button>
          <Button
            label="Open full diff"
            size="small"
            severity="secondary"
            @click="selectedCommit && emit('open-diff', selectedCommit)"
          />
        </section>
      </div>
    </div>
  </aside>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref, watch } from "vue";
import Button from "primevue/button";
import { announceA11y } from "../../services/a11yAnnouncer";
import { api } from "../../services/api";
import type { GitCommitDetail, GitGraphCommit } from "../../types";

const props = withDefaults(
  defineProps<{
    cwd: string;
    active?: boolean;
    refreshNonce?: number;
  }>(),
  { active: true },
);
const emit = defineEmits<{
  "open-file": [path: string];
  "open-diff": [commit: string];
}>();

const view = ref<"files" | "history">("files");
const filesTabRef = ref<HTMLButtonElement | null>(null);
const historyTabRef = ref<HTMLButtonElement | null>(null);
const commitDetailRef = ref<HTMLElement | null>(null);
const query = ref("");
const files = ref<Array<{ path: string }>>([]);
const filesLoading = ref(false);
const filesError = ref<string | null>(null);
const filesTruncated = ref(false);
const gitStatus = ref<Record<string, "added" | "modified" | "deleted">>({});
const gitAvailable = ref(true);
const historyLoading = ref(false);
const historyError = ref<string | null>(null);
const commits = ref<GitGraphCommit[]>([]);
const selectedCommit = ref<string | null>(null);
const commitDetail = ref<GitCommitDetail | null>(null);
let searchTimer: number | null = null;
let searchController: AbortController | null = null;
let gitStatusToken = 0;
let historyToken = 0;
let commitDetailToken = 0;
let needsRefresh = true;
let ignoredQuery: string | null = null;

function onNavTabKeydown(event: KeyboardEvent) {
  if (
    event.key !== "ArrowLeft" &&
    event.key !== "ArrowRight" &&
    event.key !== "Home" &&
    event.key !== "End"
  ) {
    return;
  }
  event.preventDefault();
  let nextView: "files" | "history" = view.value;
  if (event.key === "Home") nextView = "files";
  else if (event.key === "End") nextView = "history";
  else nextView = view.value === "files" ? "history" : "files";
  view.value = nextView;
  void nextTick(() => (nextView === "files" ? filesTabRef.value : historyTabRef.value)?.focus());
}

function absolutePath(relative: string) {
  return `${props.cwd.replace(/\/+$/, "")}/${relative}`;
}

function statusLetter(status: "added" | "modified" | "deleted") {
  return status === "added" ? "A" : status === "deleted" ? "D" : "M";
}

async function loadFiles() {
  const cwd = props.cwd;
  if (!cwd) return;
  if (searchTimer) {
    window.clearTimeout(searchTimer);
    searchTimer = null;
  }
  searchController?.abort();
  const controller = new AbortController();
  searchController = controller;
  filesLoading.value = true;
  filesError.value = null;
  try {
    const result = await api.findFiles(cwd, query.value.trim(), controller.signal, {
      limit: 500,
    });
    if (controller.signal.aborted || props.cwd !== cwd) return;
    files.value = result.matches;
    filesTruncated.value = result.truncated;
  } catch (cause) {
    if (controller.signal.aborted || props.cwd !== cwd) return;
    filesError.value = cause instanceof Error ? cause.message : "Failed to load files";
  } finally {
    if (searchController === controller) filesLoading.value = false;
  }
}

async function loadGitStatus() {
  const cwd = props.cwd;
  if (!cwd) return;
  const token = ++gitStatusToken;
  try {
    const diffs = await api.getGitDiffs(cwd);
    if (token !== gitStatusToken || props.cwd !== cwd) return;
    const working = diffs.diffs.find((diff) => diff.id === "working");
    if (!working) throw new Error("Git did not return a working-tree entry");
    const changed = await api.getGitDiffFiles("working", cwd);
    if (token !== gitStatusToken || props.cwd !== cwd) return;
    gitStatus.value = Object.fromEntries(changed.map((file) => [file.path, file.status]));
    gitAvailable.value = true;
  } catch (cause) {
    if (token !== gitStatusToken || props.cwd !== cwd) return;
    const message = cause instanceof Error ? cause.message : String(cause);
    if (message.includes("not a git repository")) {
      gitAvailable.value = false;
      gitStatus.value = {};
      return;
    }
    filesError.value = message;
  }
}

async function loadHistory() {
  const cwd = props.cwd;
  if (!cwd) return;
  const token = ++historyToken;
  historyLoading.value = true;
  historyError.value = null;
  try {
    const result = await api.getGitGraph(cwd, 200, "all");
    if (token !== historyToken || props.cwd !== cwd) return;
    commits.value = result.commits;
    gitAvailable.value = true;
  } catch (cause) {
    if (token !== historyToken || props.cwd !== cwd) return;
    const message = cause instanceof Error ? cause.message : String(cause);
    if (message.includes("not a git repository")) {
      gitAvailable.value = false;
      commits.value = [];
    } else {
      historyError.value = message;
    }
  } finally {
    if (token === historyToken) historyLoading.value = false;
  }
}

async function selectCommit(hash: string) {
  const cwd = props.cwd;
  if (!cwd) return;
  const token = ++commitDetailToken;
  selectedCommit.value = hash;
  historyError.value = null;
  try {
    const detail = await api.getGitCommitDetail(cwd, hash);
    if (token !== commitDetailToken || props.cwd !== cwd) return;
    commitDetail.value = detail;
    const count = detail.files.length;
    announceA11y(
      `Selected commit ${detail.subject}, ${count} changed file${count === 1 ? "" : "s"}.`,
    );
    await nextTick();
    commitDetailRef.value?.focus();
  } catch (cause) {
    if (token !== commitDetailToken || props.cwd !== cwd) return;
    historyError.value = cause instanceof Error ? cause.message : "Failed to load commit";
  }
}

function refresh() {
  needsRefresh = false;
  void loadFiles();
  void loadGitStatus();
  if (view.value === "history") void loadHistory();
}

watch(query, (next) => {
  if (ignoredQuery !== null && next === ignoredQuery) {
    ignoredQuery = null;
    return;
  }
  ignoredQuery = null;
  if (!props.active) {
    needsRefresh = true;
    return;
  }
  if (searchTimer) window.clearTimeout(searchTimer);
  searchTimer = window.setTimeout(() => {
    searchTimer = null;
    if (props.active) void loadFiles();
    else needsRefresh = true;
  }, 120);
});

watch(
  () => props.cwd,
  () => {
    if (searchTimer) {
      window.clearTimeout(searchTimer);
      searchTimer = null;
    }
    searchController?.abort();
    gitStatusToken++;
    historyToken++;
    commitDetailToken++;
    if (query.value !== "") {
      ignoredQuery = "";
      query.value = "";
    }
    files.value = [];
    gitStatus.value = {};
    commits.value = [];
    selectedCommit.value = null;
    commitDetail.value = null;
    if (props.active) refresh();
    else needsRefresh = true;
  },
  { immediate: true },
);

watch(
  () => props.refreshNonce,
  () => {
    if (props.active) refresh();
    else needsRefresh = true;
  },
);

watch(
  () => props.active,
  (isActive) => {
    if (isActive && needsRefresh) refresh();
  },
);

watch(view, (next) => {
  if (next === "history" && props.active && commits.value.length === 0) void loadHistory();
});

onBeforeUnmount(() => {
  if (searchTimer) window.clearTimeout(searchTimer);
  searchController?.abort();
  gitStatusToken++;
  historyToken++;
  commitDetailToken++;
});
</script>

<style scoped>
.workspace-navigator {
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--bg-secondary);
  color: var(--text-primary);
}

.workspace-nav-tabs {
  display: flex;
  align-items: center;
  border-bottom: 1px solid var(--border);
}

.workspace-nav-tabs button {
  flex: 1;
  padding: 0.5rem;
  border: 0;
  border-bottom: 2px solid transparent;
  background: transparent;
  color: var(--text-secondary);
}

.workspace-nav-tabs button.active {
  border-color: var(--accent, #3b82f6);
  color: var(--text-primary);
}

.workspace-nav-panel {
  min-height: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
}

.workspace-file-filter {
  margin: 0.55rem;
  padding: 0.5rem;
  border: 1px solid var(--border);
  border-radius: 0.35rem;
  background: var(--bg-primary);
  color: var(--text-primary);
}

.workspace-file-list,
.workspace-history-wrap {
  min-height: 0;
  flex: 1;
  overflow: auto;
}

.workspace-file-list {
  margin: 0;
  padding: 0;
  list-style: none;
}

.workspace-file-row {
  width: 100%;
  display: flex;
  gap: 0.35rem;
  padding: 0.34rem 0.65rem;
  border: 0;
  background: transparent;
  color: var(--text-secondary);
  font:
    0.78rem ui-monospace,
    SFMono-Regular,
    Menlo,
    monospace;
  text-align: left;
}

.workspace-file-row:hover,
.workspace-file-row:focus-visible {
  background: var(--bg-hover);
  color: var(--text-primary);
}

.workspace-file-name {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.workspace-file-status {
  color: var(--warning-text);
  font-weight: 700;
}

.workspace-nav-state,
.workspace-nav-note {
  padding: 0.8rem;
  color: var(--text-tertiary);
  font-size: 0.8rem;
}

.workspace-nav-state.error {
  color: var(--error-text);
}

.workspace-history-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 0.76rem;
}

.workspace-history-table th {
  position: sticky;
  top: 0;
  z-index: 1;
  padding: 0.4rem;
  background: var(--bg-secondary);
  color: var(--text-tertiary);
  text-align: left;
}

.workspace-history-table td {
  border-top: 1px solid var(--border);
  vertical-align: top;
}

.workspace-history-table button,
.workspace-commit-detail button {
  width: 100%;
  display: flex;
  flex-direction: column;
  padding: 0.4rem;
  border: 0;
  background: transparent;
  color: var(--text-secondary);
  text-align: left;
}

.workspace-history-table tr.selected {
  background: var(--bg-hover);
}

.workspace-history-table small,
.workspace-commit-detail small {
  color: var(--text-tertiary);
}

.workspace-commit-detail {
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
  padding: 0.7rem;
  border-top: 1px solid var(--border);
}
</style>
