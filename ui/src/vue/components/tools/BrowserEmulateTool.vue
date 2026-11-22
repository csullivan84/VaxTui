<!-- Vue port of components/BrowserEmulateTool.tsx. Preserves the exact DOM
     classes, data-testid, and aria contracts the e2e tests rely on. -->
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
        <span class="tool-emoji" :class="{ running: isRunning }" aria-hidden="true">📱</span>
        <span class="tool-command">{{ summary }}</span>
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

    <ToolAccessibleBody
      :expanded="isExpanded"
      :label="outputLabel"
      :plain-text="collapsedPlainText"
      body-class="tool-details"
    >
      <RunningToolTime v-if="isRunning && isExpanded" :start-time="toolInvokedAt" />
      <div class="tool-section">
        <div class="tool-label">Action:</div>
        <pre class="tool-code">{{ action || "(none)" }}</pre>
      </div>

      <div v-if="device" class="tool-section">
        <div class="tool-label">Device:</div>
        <pre class="tool-code">{{ device }}</pre>
      </div>

      <div v-if="input.width !== undefined && input.height !== undefined" class="tool-section">
        <div class="tool-label">Dimensions:</div>
        <pre class="tool-code">{{ input.width }} × {{ input.height }}</pre>
      </div>

      <div v-if="input.media" class="tool-section">
        <div class="tool-label">Media:</div>
        <pre class="tool-code">{{ input.media }}</pre>
      </div>

      <div v-if="input.color_scheme" class="tool-section">
        <div class="tool-label">Color scheme:</div>
        <pre class="tool-code">{{ input.color_scheme }}</pre>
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

interface EmulateInput {
  action?: string;
  device?: string;
  width?: number;
  height?: number;
  mobile?: boolean;
  touch?: boolean;
  device_scale_factor?: number;
  enabled?: boolean;
  media?: string;
  color_scheme?: string;
}

const props = defineProps<{
  toolInput?: unknown;
  isRunning?: boolean;
  toolInvokedAt?: string | null;
  toolResult?: LLMContent[];
  hasError?: boolean;
  executionTime?: string;
}>();

const isExpanded = useToolExpanded();

const input = computed<EmulateInput>(() =>
  typeof props.toolInput === "object" && props.toolInput !== null
    ? (props.toolInput as EmulateInput)
    : {},
);

const action = computed(() => input.value.action || "");
const device = computed(() => input.value.device || "");

const output = computed(() =>
  props.toolResult && props.toolResult.length > 0 && props.toolResult[0].Text
    ? props.toolResult[0].Text
    : "",
);

const isComplete = computed(() => !props.isRunning && props.toolResult !== undefined);

const summary = computed(() => {
  const i = input.value;
  const summaryParts: string[] = [action.value];
  if (device.value) summaryParts.push(device.value);
  if (i.width && i.height) summaryParts.push(`${i.width}×${i.height}`);
  if (i.media) summaryParts.push(i.media);
  if (i.color_scheme) summaryParts.push(i.color_scheme);
  if (i.enabled !== undefined) summaryParts.push(i.enabled ? "on" : "off");
  return summaryParts.filter(Boolean).join(" ") || "emulate";
});
const outputLabel = computed(() => `Browser emulation: ${summary.value}`);
const toggleLabel = computed(
  () =>
    (isExpanded.value
      ? `Collapse browser emulation: ${summary.value}`
      : `Expand browser emulation: ${summary.value}`) +
    toolOutcomeSuffix(isComplete.value, props.hasError),
);
const collapsedPlainText = computed(() => {
  const i = input.value;
  const parts = [`Action:\n${action.value || "(none)"}`];
  if (device.value) parts.push(`Device:\n${device.value}`);
  if (i.width !== undefined && i.height !== undefined) {
    parts.push(`Dimensions:\n${i.width} × ${i.height}`);
  }
  if (i.media) parts.push(`Media:\n${i.media}`);
  if (i.color_scheme) parts.push(`Color scheme:\n${i.color_scheme}`);
  if (isComplete.value && output.value) {
    parts.push(`Output${props.hasError ? " (Error)" : ""}:\n${output.value}`);
  }
  return parts.join("\n\n");
});
</script>
