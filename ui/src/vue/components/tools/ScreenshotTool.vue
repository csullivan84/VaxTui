<!-- Vue port of components/ScreenshotTool.tsx. Default expanded.
     Preserves: .screenshot-tool, .screenshot-tool-header, .screenshot-tool-summary,
     .screenshot-tool-emoji 📷, .screenshot-tool-filename, .screenshot-tool-scheme,
     .screenshot-tool-toggle,
     .screenshot-tool-details, .screenshot-tool-section, .screenshot-tool-label,
     .screenshot-tool-time, .screenshot-tool-image-container, .tool-image-responsive,
     .screenshot-tool-error, .screenshot-tool-success, .screenshot-tool-error-message,
     data-testid tool-call-running/completed. -->
<template>
  <div
    class="screenshot-tool"
    :data-testid="isComplete ? 'tool-call-completed' : 'tool-call-running'"
  >
    <div
      class="screenshot-tool-header"
      role="button"
      tabindex="0"
      :aria-expanded="isExpanded"
      :aria-label="toggleLabel"
      @click="isExpanded = !isExpanded"
      @keydown.enter.prevent="isExpanded = !isExpanded"
      @keydown.space.prevent="isExpanded = !isExpanded"
    >
      <div class="screenshot-tool-summary">
        <span class="screenshot-tool-emoji" :class="{ running: isRunning }" aria-hidden="true"
          >📷</span
        >
        <span class="screenshot-tool-filename" :title="filename">{{ filename }}</span>
        <span
          v-if="colorScheme"
          class="screenshot-tool-scheme"
          :title="`prefers-color-scheme: ${colorScheme}`"
          >{{ colorScheme }}</span
        >
        <ToolStatusIcon v-if="isComplete && hasError" state="error" class="screenshot-tool-error" />
        <ToolStatusIcon v-if="isComplete && !hasError" state="ok" class="screenshot-tool-success" />
      </div>
      <button
        type="button"
        class="screenshot-tool-toggle"
        tabindex="-1"
        :aria-label="toggleLabel"
        :aria-expanded="isExpanded"
        @click.stop="isExpanded = !isExpanded"
      >
        <ToolChevron :expanded="isExpanded" />
      </button>
    </div>

    <ToolAccessibleBody
      :expanded="isExpanded"
      :label="outputLabel"
      :plain-text="collapsedPlainText"
      body-class="screenshot-tool-details"
    >
      <RunningToolTime v-if="isRunning && isExpanded" :start-time="toolInvokedAt" />
      <div v-if="isComplete && !hasError && imageUrl" class="screenshot-tool-section">
        <div v-if="executionTime" class="screenshot-tool-label">
          <span>Screenshot:</span>
          <span class="screenshot-tool-time">{{ executionTime }}</span>
        </div>
        <div class="screenshot-tool-image-container">
          <CommentableImage
            :src="imageUrl"
            :alt="`Screenshot: ${filename}`"
            :path="screenshotPath"
            :width="imageWidth"
            :height="imageHeight"
            :source-width="sourceSize?.width"
            :source-height="sourceSize?.height"
            :needs-auto-orient="needsAutoOrient"
          />
        </div>
      </div>

      <div v-if="isComplete && hasError" class="screenshot-tool-section">
        <div class="screenshot-tool-label">
          <span>Error:</span>
          <span v-if="executionTime" class="screenshot-tool-time">{{ executionTime }}</span>
        </div>
        <pre class="screenshot-tool-error-message">{{
          toolResult && toolResult[0]?.Text ? toolResult[0].Text : "Screenshot capture failed"
        }}</pre>
      </div>

      <div v-if="isRunning" class="screenshot-tool-section">
        <div class="screenshot-tool-label">Capturing screenshot...</div>
      </div>
    </ToolAccessibleBody>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";
import type { LLMContent } from "../../../types";
import ToolAccessibleBody from "./ToolAccessibleBody.vue";
import CommentableImage from "../CommentableImage.vue";
import { displayNeedsAutoOrient, displaySourceSize } from "../../../utils/imageComment";
import ToolChevron from "./ToolChevron.vue";
import RunningToolTime from "./RunningToolTime.vue";
import ToolStatusIcon from "./ToolStatusIcon.vue";
import { toolOutcomeSuffix } from "../../utils/toolStatus";

const props = defineProps<{
  toolInput?: unknown;
  isRunning?: boolean;
  toolInvokedAt?: string | null;
  toolResult?: LLMContent[];
  hasError?: boolean;
  executionTime?: string;
  display?: unknown; // Display data from the tool_result Content
}>();

// Default to expanded.
const isExpanded = ref(true);

const getStringField = (input: unknown, field: string): string | undefined => {
  if (
    typeof input === "object" &&
    input !== null &&
    field in input &&
    typeof (input as Record<string, unknown>)[field] === "string"
  ) {
    return (input as Record<string, string>)[field];
  }
  return undefined;
};

const filename = computed(
  () =>
    getStringField(props.toolInput, "path") ||
    getStringField(props.toolInput, "id") ||
    getStringField(props.toolInput, "selector") ||
    "screenshot",
);

// The prefers-color-scheme the page was captured with, if one was set.
const colorScheme = computed(() => getStringField(props.display, "color_scheme"));

// Construct image URL from the tool result's image content.
// The server replaces inline base64 data with a URL to /api/message/{id}/image/...
const imageContent = computed(() =>
  props.toolResult && props.toolResult.length >= 2 ? props.toolResult[1] : undefined,
);
// Fall back to the on-disk screenshot served via Display.url. Text-only models
// (e.g. deepseek-v4-flash, GLM 5.2) get a text-only tool result with no image
// content, but the screenshot is still saved to disk and surfaced via Display.
const displayUrl = computed(() => getStringField(props.display, "url"));
const imageUrl = computed(() => imageContent.value?.DisplayImageURL || displayUrl.value);
// On-disk path of the full-size screenshot (Display.path), so image comments
// can point the agent at a file it can crop rather than at an image endpoint.
const screenshotPath = computed(() => getStringField(props.display, "path"));
// Dimensions of that file, which exceed the rendered image's when the
// screenshot had to be downscaled for the model.
const sourceSize = computed(() => displaySourceSize(props.display));
// An EXIF-rotated source file: its stored pixels are turned relative to both
// sourceSize and what the browser draws, so a crop has to auto-orient first.
const needsAutoOrient = computed(() => displayNeedsAutoOrient(props.display));
const imageWidth = computed(() => imageContent.value?.DisplayWidth);
const imageHeight = computed(() => imageContent.value?.DisplayHeight);

const isComplete = computed(() => !props.isRunning && props.toolResult !== undefined);
const errorText = computed(() => props.toolResult?.[0]?.Text || "Screenshot capture failed");
// The header's aria-label replaces its text, so it names the scheme too.
const schemeSuffix = computed(() =>
  colorScheme.value ? `, ${colorScheme.value} color scheme` : "",
);
const outputLabel = computed(() => `Screenshot result for ${filename.value}${schemeSuffix.value}`);
const toggleLabel = computed(
  () =>
    (isExpanded.value
      ? `Collapse screenshot result for ${filename.value}${schemeSuffix.value}`
      : `Expand screenshot result for ${filename.value}${schemeSuffix.value}`) +
    toolOutcomeSuffix(isComplete.value, props.hasError),
);
const collapsedPlainText = computed(() => {
  const parts = [`Filename:\n${filename.value}`];
  if (colorScheme.value) parts.push(`Color scheme:\n${colorScheme.value}`);
  if (isComplete.value && props.hasError) parts.push(`Error:\n${errorText.value}`);
  if (isComplete.value && !props.hasError && imageUrl.value) {
    parts.push(`Link:\nOpen screenshot: ${imageUrl.value}`);
  }
  return parts.join("\n\n");
});
</script>
