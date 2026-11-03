<!-- browser pdf action: the link under the header opens the saved PDF;
     expanding previews it in the browser's own PDF viewer. The link sits
     outside the role="button" header so it stays its own tab stop. -->
<template>
  <div class="tool" :data-testid="isComplete ? 'tool-call-completed' : 'tool-call-running'">
    <div
      class="tool-header"
      role="button"
      tabindex="0"
      :aria-expanded="isExpanded"
      :aria-label="toggleLabel"
      @click="isExpanded = !isExpanded"
      @keydown.enter.prevent="isExpanded = !isExpanded"
      @keydown.space.prevent="isExpanded = !isExpanded"
    >
      <div class="tool-summary">
        <span class="tool-emoji" :class="{ running: isRunning }" aria-hidden="true">📄</span>
        <span class="tool-command">pdf</span>
        <ToolStatusIcon v-if="isComplete && hasError" state="error" class="tool-error" />
        <ToolStatusIcon v-if="isComplete && !hasError" state="ok" class="tool-success" />
      </div>
      <button
        type="button"
        class="tool-toggle"
        tabindex="-1"
        :aria-label="toggleLabel"
        :aria-expanded="isExpanded"
        @click.stop="isExpanded = !isExpanded"
      >
        <ToolChevron :expanded="isExpanded" />
      </button>
    </div>
    <a v-if="pdf" class="pdf-tool-link" :href="pdf.url" target="_blank" rel="noopener"
      >Open PDF {{ pdf.path }}</a
    >

    <ToolAccessibleBody
      :expanded="isExpanded"
      :label="outputLabel"
      :plain-text="collapsedPlainText"
      body-class="tool-details"
    >
      <RunningToolTime v-if="isRunning && isExpanded" :start-time="toolInvokedAt" />
      <div v-if="isComplete && pdf && isExpanded" class="tool-section">
        <iframe class="pdf-tool-preview" :src="pdf.url" :title="`PDF preview of ${pdf.path}`" />
      </div>
      <div v-if="isComplete && output" class="tool-section">
        <div class="tool-label">
          Output{{ hasError ? " (Error)" : "" }}:
          <span v-if="executionTime" class="tool-time">{{ executionTime }}</span>
        </div>
        <pre :class="`tool-code ${hasError ? 'error' : ''}`">{{ output }}</pre>
      </div>
    </ToolAccessibleBody>
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import type { LLMContent } from "../../../types";
import { useToolExpanded } from "../../composables/toolDetail";
import ToolAccessibleBody from "./ToolAccessibleBody.vue";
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
  display?: unknown;
}>();

const isExpanded = useToolExpanded();

const pdf = computed(() => {
  const d = props.display as Record<string, unknown> | null | undefined;
  if (d?.type !== "pdf" || typeof d.url !== "string" || typeof d.path !== "string") {
    return undefined;
  }
  return { url: d.url, path: d.path };
});

const output = computed(() => props.toolResult?.[0]?.Text ?? "");

const isComplete = computed(() => !props.isRunning && props.toolResult !== undefined);
const outputLabel = computed(() => (pdf.value ? `Browser PDF ${pdf.value.path}` : "Browser PDF"));
const toggleLabel = computed(
  () =>
    (isExpanded.value ? `Collapse ${outputLabel.value}` : `Expand ${outputLabel.value}`) +
    toolOutcomeSuffix(isComplete.value, props.hasError),
);
const collapsedPlainText = computed(() =>
  isComplete.value && output.value
    ? `Output${props.hasError ? " (Error)" : ""}:\n${output.value}`
    : "",
);
</script>
