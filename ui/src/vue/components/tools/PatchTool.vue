<!-- Vue port of components/PatchTool.tsx. Drives the framework-agnostic
     @pierre/diffs FileDiff renderer (via the useFileDiffInstance composable)
     against the shared syntax-highlighting worker pool, matching React's
     <PatchDiff>/<MultiFileDiff>.

     Approach: getSingularPatch (unified diff strings) / parseDiffFromFile
     (old/new file snapshots) parse the diff into FileDiffMetadata; the
     composable creates a <diffs-container> custom element and hydrates a
     FileDiff instance with the worker pool, so shiki/TextMate tokenization runs
     off the main thread. The previous SSR path (preloadPatchDiff /
     preloadDiffHTML) ran synchronous WASM highlighting on the main thread,
     which froze the UI for seconds in conversations with many diffs.

     Error handling: parsing failures set diffError and fall back to a raw
     <pre>, replacing the React class-based error boundary.

     Preserves: .patch-tool, .patch-tool-details, .patch-tool-header,
     .patch-tool-toggle, .patch-tool-emoji, data-testid tool-call-completed,
     and all other classes from the React original. The header's icon buttons
     (open in editor / diff mode / expand) share .patch-tool-icon-btn; the
     per-button classes remain as selector hooks for tests. -->
<template>
  <div class="patch-tool" :data-testid="isComplete ? 'tool-call-completed' : 'tool-call-running'">
    <div
      class="patch-tool-header"
      role="button"
      tabindex="0"
      :aria-expanded="isExpanded"
      :aria-label="toggleLabel"
      @click="isExpanded = !isExpanded"
      @keydown.enter.prevent="isExpanded = !isExpanded"
      @keydown.space.prevent="isExpanded = !isExpanded"
    >
      <div class="patch-tool-summary">
        <span class="patch-tool-emoji" :class="{ running: isRunning }" aria-hidden="true">🖋️</span>
        <button
          v-if="showOpenInEditor"
          type="button"
          class="patch-tool-filename patch-tool-open-file"
          :title="`Open ${filename} in workspace`"
          @click.stop="openInEditor"
        >
          {{ filename }}
        </button>
        <span v-else class="patch-tool-filename" :title="filename">{{ filename }}</span>
        <ToolStatusIcon
          v-if="isComplete && hasError"
          state="error"
          class="patch-tool-error"
          label="Patch failed"
        />
        <ToolStatusIcon
          v-if="isComplete && !hasError"
          state="ok"
          class="patch-tool-success"
          label="Patch applied"
        />
      </div>
      <div class="patch-tool-header-controls">
        <button
          v-if="showOpenInEditor"
          v-tooltip.top="'Open in editor'"
          class="patch-tool-icon-btn patch-tool-open-editor"
          type="button"
          aria-label="Open in editor"
          @click.stop="openInEditor"
        >
          <svg
            width="14"
            height="14"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <path d="M12 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7" />
            <path d="M18.4 2.6a2 2 0 0 1 2.9 2.9L12 14.8l-3.9 1 1-3.9Z" />
          </svg>
        </button>
        <button
          v-if="showDiffToggle"
          v-tooltip.top="sideBySide ? 'Switch to inline diff' : 'Switch to side-by-side diff'"
          class="patch-tool-icon-btn patch-tool-diff-mode-toggle"
          type="button"
          :aria-label="sideBySide ? 'Switch to inline diff' : 'Switch to side-by-side diff'"
          @click.stop="toggleSideBySide"
        >
          <svg
            width="14"
            height="14"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <rect x="3" y="4" width="18" height="16" rx="2" />
            <!-- Split view: one divider down the middle.
                 Inline view: stacked rows. -->
            <path v-if="sideBySide" d="M12 4v16" />
            <path v-else d="M3 9.3h18M3 14.7h18" />
          </svg>
        </button>
        <button
          type="button"
          class="patch-tool-icon-btn patch-tool-toggle"
          tabindex="-1"
          :aria-label="toggleLabel"
          :aria-expanded="isExpanded"
          @click.stop="isExpanded = !isExpanded"
        >
          <ToolChevron :expanded="isExpanded" />
        </button>
      </div>
    </div>

    <ToolAccessibleBody
      :expanded="isExpanded"
      :label="outputLabel"
      :plain-text="collapsedPlainText"
      body-class="patch-tool-details"
    >
      <RunningToolTime v-if="isRunning && isExpanded" :start-time="toolInvokedAt" />
      <div v-if="isComplete && !hasError && hasDiff" class="patch-tool-section">
        <div v-if="patchFiles.length > 1" class="patch-tool-diffs-container patch-tool-file-list">
          <PatchFileDiff
            v-for="file in patchFiles"
            :key="file.path"
            :path="file.path"
            :diff="file.diff"
            :status="file.status"
            :additions="file.additions"
            :deletions="file.deletions"
            :side-by-side="sideBySide"
            :theme-type="themeType"
          />
        </div>
        <div v-else class="patch-tool-diffs-container">
          <!-- The FileDiff renderer (driven by useFileDiffInstance) creates its
               own <diffs-container> custom element here and renders into its
               shadow root, so the diff's scoped <style> blocks never leak into
               the page. Highlighting runs off the main thread via the shared
               @pierre/diffs worker pool, matching React's <PatchDiff>.

               Hydration is deferred until the tool is near the viewport
               (useNearViewport): a huge conversation can hold hundreds of
               diffs, and hydrating them all adds ~200k shadow-DOM elements
               that make every window resize re-lay-out for seconds. -->
          <div
            ref="diffHostEl"
            class="patch-tool-diff-host"
            :style="rendered ? undefined : { minHeight: placeholderHeight }"
          ></div>
          <pre v-if="diffError && rawDiff" class="patch-tool-raw-diff">{{ rawDiff }}</pre>
        </div>
      </div>

      <div v-if="isComplete && hasError" class="patch-tool-section">
        <pre class="patch-tool-error-message">{{ errorMessage || "Patch failed" }}</pre>
      </div>

      <div v-if="isRunning" class="patch-tool-section">
        <div class="patch-tool-label">Applying patch...</div>
      </div>
    </ToolAccessibleBody>
  </div>
</template>

<script lang="ts">
import { ref as moduleRef } from "vue";

// One MediaQueryList for every card, read at module load rather than in setup.
// On a mobile viewport window.innerWidth forces a synchronous layout, and setup
// runs after the card's mount placeholder has been removed but before the card
// is inserted: that layout clamps the transcript's scrollTop by the
// placeholder's height, which autoscroll then reads as a user scroll-up.
const mobileQuery = window.matchMedia("(max-width: 767px)");
const isMobile = moduleRef(mobileQuery.matches);
mobileQuery.addEventListener("change", (event) => (isMobile.value = event.matches));
</script>

<script setup lang="ts">
import { computed, ref, watch, onMounted, onUnmounted } from "vue";
import type { LLMContent } from "../../../types";
import { announceToolA11y } from "../../../services/a11yAnnouncer";
import { useToolExpanded } from "../../composables/toolDetail";
import ToolAccessibleBody from "./ToolAccessibleBody.vue";
import type {
  FileContents,
  SupportedLanguages,
  ThemeTypes,
  ThemesType,
  FileDiffMetadata,
  FileDiffOptions,
} from "@pierre/diffs";
import { getSingularPatch, parseDiffFromFile } from "@pierre/diffs";
import { isDarkModeActive } from "../../../services/theme";
import { useSideBySidePreference } from "../../composables/diffViewPreference";
import { useFileDiffInstance } from "../../composables/fileDiffInstance";
import { extractChangedSymbols } from "../../../utils/changedSymbols";
import { useNearViewport } from "../../composables/nearViewport";
import { useOpenFileEditor } from "../../composables/fileEditor";
import ToolChevron from "./ToolChevron.vue";
import RunningToolTime from "./RunningToolTime.vue";
import ToolStatusIcon from "./ToolStatusIcon.vue";
import { toolOutcomeSuffix } from "../../utils/toolStatus";
import PatchFileDiff from "./PatchFileDiff.vue";

const DIFF_THEMES: ThemesType = { dark: "github-dark", light: "github-light" };

interface PatchDisplayData {
  path: string;
  diff?: string;
  oldContent?: string;
  newContent?: string;
}

interface PatchFile {
  path: string;
  diff: string;
  status: "added" | "deleted" | "modified";
  additions: number;
  deletions: number;
}

// Map file extension to language for syntax highlighting
function getLanguageFromPath(path: string): SupportedLanguages {
  const ext = path.split(".").pop()?.toLowerCase() || "";
  const langMap: Record<string, SupportedLanguages> = {
    ts: "typescript",
    tsx: "tsx",
    js: "javascript",
    jsx: "jsx",
    py: "python",
    rb: "ruby",
    go: "go",
    rs: "rust",
    java: "java",
    c: "c",
    cpp: "cpp",
    h: "c",
    hpp: "cpp",
    cs: "csharp",
    php: "php",
    swift: "swift",
    kt: "kotlin",
    scala: "scala",
    sh: "bash",
    bash: "bash",
    zsh: "bash",
    fish: "fish",
    ps1: "powershell",
    sql: "sql",
    html: "html",
    htm: "html",
    css: "css",
    scss: "scss",
    sass: "sass",
    less: "less",
    json: "json",
    xml: "xml",
    yaml: "yaml",
    yml: "yaml",
    toml: "toml",
    ini: "ini",
    md: "markdown",
    markdown: "markdown",
    txt: "text",
    dockerfile: "dockerfile",
    makefile: "makefile",
    cmake: "cmake",
    lua: "lua",
    perl: "perl",
    r: "r",
    vue: "vue",
    svelte: "svelte",
    astro: "astro",
  };
  return langMap[ext] || "text";
}

const props = defineProps<{
  toolInput?: unknown;
  isRunning?: boolean;
  toolInvokedAt?: string | null;
  toolResult?: LLMContent[];
  hasError?: boolean;
  executionTime?: string;
  display?: unknown;
  onCommentTextChange?: (text: string) => void;
}>();

// State
// Prefer expanded by default on success (visual diffs); errors / SR mode also expand.
const isExpanded = useToolExpanded();
if (!props.hasError) {
  isExpanded.value = true;
}
const outputLabel = computed(() => `Patch output for \`${filename.value}\``);
const toggleLabel = computed(
  () =>
    (isExpanded.value
      ? `Collapse patch for \`${filename.value}\``
      : `Expand patch for \`${filename.value}\``) +
    toolOutcomeSuffix(isComplete.value, props.hasError),
);
const collapsedPlainText = computed(() => {
  if (!isComplete.value) return "";
  if (props.hasError) return errorMessage.value || "Patch failed";
  const summary = `${filename.value}: +${lineChanges.value.additions} −${lineChanges.value.deletions} lines`;
  const symbols = changedSymbols.value;
  const symbolSummary = symbols.length
    ? `\nChanged symbols (heuristic): ${symbols.slice(0, 12).join(", ")}${symbols.length > 12 ? ", …" : ""}`
    : "";
  return rawDiff.value ? `${summary}${symbolSummary}\n\n${rawDiff.value}` : `${summary}${symbolSummary}`;
});

watch(
  () => [props.isRunning, isComplete.value] as const,
  ([running, complete], prev) => {
    if (prev?.[0] && !running && complete) {
      void announceToolA11y(
        "patch",
        props.hasError ? `Patch failed: ${filename.value}` : `Patch applied: ${filename.value}`,
      );
    }
  },
);
const { sideBySidePreference, setSideBySidePreference } = useSideBySidePreference();
const sideBySide = computed(() => !isMobile.value && sideBySidePreference.value);
// Host element for the FileDiff renderer's <diffs-container>.
const diffHostEl = ref<HTMLElement | null>(null);
// Whether this tool has ever been near the viewport. Diff parsing + FileDiff
// hydration are deferred until then: hundreds of off-screen hydrated diffs
// otherwise dominate whole-page layout (window resizes).
const nearViewport = useNearViewport(diffHostEl);

// Reactive theme tracking (mirrors the React useThemeType hook)
const themeType = ref<ThemeTypes>(isDarkModeActive() ? "dark" : "light");

let themeObserver: MutationObserver | null = null;
onMounted(() => {
  themeObserver = new MutationObserver((mutations) => {
    for (const mutation of mutations) {
      if (mutation.attributeName === "class") {
        themeType.value = isDarkModeActive() ? "dark" : "light";
      }
    }
  });
  themeObserver.observe(document.documentElement, { attributes: true });
});
onUnmounted(() => {
  themeObserver?.disconnect();
});

function toggleSideBySide() {
  setSideBySidePreference(!sideBySidePreference.value);
}

// Computed properties
const path = computed(() => {
  const ti = props.toolInput;
  if (
    typeof ti === "object" &&
    ti !== null &&
    "path" in ti &&
    typeof (ti as { path: unknown }).path === "string"
  ) {
    return (ti as { path: string }).path;
  }
  return typeof ti === "string" ? ti : "";
});

// A patch to a file on another machine (an ssh_target other than this
// host's "localhost"; older calls said ""): its display path is
// "MACHINE:PATH", and the editor here can't open it.
const onVM = computed(() => {
  const ti = props.toolInput;
  const target = typeof ti === "object" && ti !== null ? (ti as { ssh_target?: unknown }).ssh_target : undefined;
  return typeof target === "string" && target !== "" && target !== "localhost";
});

const displayData = computed<PatchDisplayData | null>(() => {
  const d = props.display;
  if (d && typeof d === "object" && "path" in d) {
    return d as PatchDisplayData;
  }
  return null;
});

const errorMessage = computed(() =>
  props.toolResult && props.toolResult.length > 0 && props.toolResult[0].Text
    ? props.toolResult[0].Text
    : "",
);

const isComplete = computed(() => !props.isRunning && props.toolResult !== undefined);

const hasDiff = computed(
  () =>
    displayData.value != null &&
    (displayData.value.diff ||
      (displayData.value.oldContent != null && displayData.value.newContent != null)),
);

function parsePatchFiles(diff: string): PatchFile[] {
  const starts = [...diff.matchAll(/(?:^|\n)--- ([^\n]+)\n\+\+\+ ([^\n]+)\n/g)];
  return starts.map((match, index) => {
    const start = match.index! + (match[0].startsWith("\n") ? 1 : 0);
    const end = index + 1 < starts.length ? starts[index + 1].index! + 1 : diff.length;
    const fileDiff = diff.slice(start, end);
    const oldPath = match[1];
    const newPath = match[2];
    const status =
      oldPath === "/dev/null" ? "added" : newPath === "/dev/null" ? "deleted" : "modified";
    const lines = fileDiff.split("\n");
    return {
      path: status === "deleted" ? oldPath : newPath,
      diff: fileDiff,
      status,
      additions: lines.filter((line) => line.startsWith("+") && !line.startsWith("+++")).length,
      deletions: lines.filter((line) => line.startsWith("-") && !line.startsWith("---")).length,
    };
  });
}

const patchFiles = computed(() => parsePatchFiles(displayData.value?.diff || ""));
const filename = computed(() =>
  patchFiles.value.length > 1
    ? `${patchFiles.value.length} files changed`
    : displayData.value?.path || path.value || "patch",
);

const showDiffToggle = computed(
  () => !isMobile.value && isExpanded.value && isComplete.value && !props.hasError && hasDiff.value,
);

// Path to open in the editor: the display data's path (absolutized by the patch
// tool) falling back to the tool input's path — which is whatever the agent
// passed, so possibly relative. Not the "patch" placeholder `filename` uses
// when neither is known.
const editorPath = computed(() =>
  patchFiles.value.length > 1 ? "" : displayData.value?.path || path.value,
);

// "Open in editor" opens that file in the Workbench editor (where the fuzzy
// finder opens files too). Hidden when we don't know the path, or
// while the patch is still being applied — the file is mid-write then. Still
// offered for a failed patch: seeing the file as it stands is what you want.
const openEditor = useOpenFileEditor();
const showOpenInEditor = computed(() => !!editorPath.value && isComplete.value && !onVM.value);

function openInEditor() {
  openEditor(editorPath.value);
}

// Raw diff string for fallback display
const rawDiff = computed(() => {
  if (!displayData.value) return "";
  return displayData.value.diff ?? "";
});

const changedSymbols = computed(() => extractChangedSymbols(rawDiff.value));

const lineChanges = computed(() => {
  const diff = rawDiff.value;
  if (diff) {
    let additions = 0;
    let deletions = 0;
    for (const line of diff.split("\n")) {
      if (line.startsWith("+++") || line.startsWith("---")) continue;
      if (line.startsWith("+")) additions++;
      else if (line.startsWith("-")) deletions++;
    }
    return { additions, deletions };
  }
  const oldLines = displayData.value?.oldContent?.split("\n") ?? [];
  const newLines = displayData.value?.newContent?.split("\n") ?? [];
  let start = 0;
  while (start < oldLines.length && start < newLines.length && oldLines[start] === newLines[start]) {
    start++;
  }
  let oldEnd = oldLines.length;
  let newEnd = newLines.length;
  while (
    oldEnd > start &&
    newEnd > start &&
    oldLines[oldEnd - 1] === newLines[newEnd - 1]
  ) {
    oldEnd--;
    newEnd--;
  }
  return {
    additions: newEnd - start,
    deletions: oldEnd - start,
  };
});

// FileDiff render options derived from the current side-by-side + theme state.
const diffOptions = computed<FileDiffOptions<undefined, undefined>>(() => ({
  diffStyle: sideBySide.value ? "split" : "unified",
  theme: DIFF_THEMES,
  themeType: themeType.value,
  disableFileHeader: true,
}));

// Parse the diff into FileDiff metadata. getSingularPatch handles unified diff
// strings; parseDiffFromFile handles legacy old/new file-content snapshots
// (immune to content that looks like diff headers, mirroring React's
// MultiFileDiff path). Returns null when there's nothing renderable or parsing
// fails (the template falls back to the raw <pre>).
const fileDiff = computed<FileDiffMetadata | null>(() => {
  const dd = displayData.value;
  if (!dd) return null;
  try {
    if (dd.oldContent != null && dd.newContent != null) {
      const lang = getLanguageFromPath(dd.path);
      const oldFile: FileContents = { name: dd.path, contents: dd.oldContent, lang };
      const newFile: FileContents = { name: dd.path, contents: dd.newContent, lang };
      return parseDiffFromFile(oldFile, newFile);
    }
    if (dd.diff) {
      return getSingularPatch(dd.diff);
    }
  } catch (e) {
    console.warn("PatchTool diff parse error:", e);
  }
  return null;
});

// True when we have a diff to show but couldn't parse it into renderable
// metadata — the template then falls back to the raw <pre>. Gated on
// nearViewport so the parse itself is deferred with hydration. Derived (no
// side effects) so it stays correct as inputs change.
const diffError = computed(() => nearViewport.value && hasDiff.value && fileDiff.value == null);

// Rough height reserved for a not-yet-hydrated diff so scrolling up through
// history doesn't shift as diffs hydrate. ~18px per diff line; snapshots
// (old/new content) render only changed hunks, so estimate conservatively.
const placeholderHeight = computed(() => {
  const dd = displayData.value;
  if (!dd) return "0";
  let lines = 4;
  if (dd.diff) {
    lines = dd.diff.split("\n").length;
  } else if (dd.newContent != null && dd.oldContent != null) {
    lines = Math.min(
      Math.abs(dd.newContent.split("\n").length - dd.oldContent.split("\n").length) + 8,
      80,
    );
  }
  return `${Math.min(lines * 18, 2000)}px`;
});

// Where this tool renders relative to the viewport: see nearViewport above.

// Drive the FileDiff renderer (off-main-thread tokenization via the shared
// worker pool) whenever the parsed diff + options are ready and the section is
// visible. Returns null inputs (teardown) when the section is collapsed/errored
// so we don't render hidden diffs.
const { rendered } = useFileDiffInstance(diffHostEl, () => {
  if (
    !nearViewport.value ||
    !isExpanded.value ||
    !isComplete.value ||
    props.hasError ||
    !hasDiff.value
  ) {
    return null;
  }
  const fd = fileDiff.value;
  if (!fd) return null;
  return { fileDiff: fd, options: diffOptions.value };
});
</script>
