<!-- goal_done: the agent claims the conversation's /goal is met. Shelley checks
     the claim after the turn (verify command, then a reviewer); the outcome
     shows as a goal notice and in the status bar's goal line. -->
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
        <span class="tool-emoji" :class="{ running: isRunning }" aria-hidden="true">🎯</span>
        <span class="tool-command">Goal claimed done: {{ firstLine || "..." }}</span>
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
      label="Goal claim"
      :plain-text="collapsedPlainText"
      body-class="tool-details"
    >
      <RunningToolTime v-if="isRunning && isExpanded" :start-time="toolInvokedAt" />
      <div class="tool-section">
        <div class="tool-label">
          Evidence:
          <span v-if="executionTime" class="tool-time">{{ executionTime }}</span>
        </div>
        <div class="tool-code">{{ evidence || "(empty)" }}</div>
      </div>
      <div v-if="isComplete" class="tool-section">
        <div class="tool-label">{{ hasError ? "Error:" : "Result:" }}</div>
        <div :class="['tool-code', { error: hasError }]">{{ resultText }}</div>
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
}>();

const isExpanded = useToolExpanded();

const evidence = computed(() => {
  const ti = props.toolInput;
  if (typeof ti === "object" && ti !== null && "evidence" in ti) {
    const v = (ti as { evidence: unknown }).evidence;
    if (typeof v === "string") return v;
  }
  return "";
});
const firstLine = computed(() => evidence.value.trim().split(/\r?\n/)[0] ?? "");
const resultText = computed(
  () =>
    props.toolResult
      ?.map((r) => r.Text)
      .filter(Boolean)
      .join("") || "",
);
const isComplete = computed(() => !props.isRunning && props.toolResult !== undefined);
const toggleLabel = computed(
  () =>
    (isExpanded.value ? "Collapse goal claim" : "Expand goal claim") +
    toolOutcomeSuffix(isComplete.value, props.hasError),
);
const collapsedPlainText = computed(() => {
  const claim = `Evidence:\n${evidence.value || "(empty)"}`;
  return isComplete.value
    ? `${claim}\n\n${props.hasError ? "Error" : "Result"}:\n${resultText.value}`
    : claim;
});
</script>
