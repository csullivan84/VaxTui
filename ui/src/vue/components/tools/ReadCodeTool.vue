<!-- read_code: batched text searches and numbered line reads. Collapsed, the
     requests and result stay in the a11y tree as plain text. -->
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
        <span class="tool-emoji" :class="{ running: isRunning }" aria-hidden="true">🔎</span>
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
      <div v-for="group in groups" :key="group.label" class="tool-section">
        <div class="tool-label">{{ group.label }}:</div>
        <ul class="read-code-requests">
          <li v-for="(item, i) in group.items" :key="i">
            <code>{{ item.title }}</code>
            <span v-for="[key, value] in item.fields" :key="key">, {{ key }}: {{ value }}</span>
          </li>
        </ul>
      </div>
      <div v-if="isComplete" class="tool-section">
        <div class="tool-label">
          Code{{ hasError ? " (Error)" : "" }}:
          <span v-if="executionTime" class="tool-time">{{ executionTime }}</span>
        </div>
        <pre :class="`tool-code read-code-excerpt ${hasError ? 'error' : ''}`">{{
          output || "(no output)"
        }}</pre>
      </div>
    </ToolAccessibleBody>
  </div>
</template>

<script setup lang="ts">
import { computed, watch } from "vue";
import type { LLMContent } from "../../../types";
import { announceToolA11y } from "../../../services/a11yAnnouncer";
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

function record(value: unknown): Record<string, unknown> {
  return typeof value === "object" && value !== null ? (value as Record<string, unknown>) : {};
}

type Group = {
  label: string;
  one: string;
  items: { title: string; fields: [string, string][] }[];
};

const groups = computed<Group[]>(() => {
  const input = record(props.toolInput);
  const specs: [string, string, string, string][] = [
    ["searches", "Searches", "search", "query"],
    ["reads", "Reads", "read", "path"],
  ];
  return specs.flatMap(([key, label, one, titleKey]) => {
    const requests = input[key];
    if (!Array.isArray(requests) || requests.length === 0) return [];
    return [
      {
        label,
        one,
        items: requests.map((item: unknown) => {
          const fields = record(item);
          return {
            title: String(fields[titleKey] ?? ""),
            fields: Object.entries(fields)
              .filter(([name]) => name !== titleKey)
              .map(([name, value]): [string, string] => [name, String(value)]),
          };
        }),
      },
    ];
  });
});

const output = computed(() => props.toolResult?.[0]?.Text ?? "");
const isComplete = computed(() => !props.isRunning && props.toolResult !== undefined);

const summary = computed(() => {
  const counts = groups.value.map(
    (g) => `${g.items.length} ${g.items.length === 1 ? g.one : g.label.toLowerCase()}`,
  );
  return counts.length ? `read_code: ${counts.join(", ")}` : "read_code";
});
const outputLabel = computed(() => `Code ${summary.value.replace(/^read_code:? ?/, "") || "read"}`);
const toggleLabel = computed(
  () =>
    (isExpanded.value ? `Collapse ${summary.value}` : `Expand ${summary.value}`) +
    toolOutcomeSuffix(isComplete.value, props.hasError),
);

const requestsText = computed(() =>
  groups.value
    .map(
      (g) =>
        `${g.label}:\n` +
        g.items
          .map((i) => [i.title, ...i.fields.map(([k, v]) => `${k}: ${v}`)].join(", "))
          .join("\n"),
    )
    .join("\n\n"),
);
const collapsedPlainText = computed(() => {
  const parts = requestsText.value ? [requestsText.value] : [];
  if (isComplete.value) {
    parts.push(`Code${props.hasError ? " (Error)" : ""}:\n${output.value || "(no output)"}`);
  }
  return parts.join("\n\n");
});

watch(
  () => [props.isRunning, props.toolResult] as const,
  ([running, result], prev) => {
    if (prev?.[0] && !running && result !== undefined) {
      void announceToolA11y(
        "read_code",
        props.hasError
          ? `Code read failed: ${summary.value}`
          : `Code read finished: ${summary.value}`,
      );
    }
  },
);
</script>

<style scoped>
.read-code-requests {
  margin: 0;
  padding-inline-start: 1.2em;
  overflow-wrap: anywhere;
}
.read-code-excerpt {
  white-space: pre;
  overflow-x: auto;
}
</style>
