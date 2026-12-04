<!-- Compact one-line generation metadata rendered inside the shared context card. -->
<template>
  <div v-if="model" class="model-bar generation-context-item">
    <span class="generation-context-icon" aria-hidden="true">🤖</span>
    <span class="generation-context-copy model-bar-copy">
      <span class="generation-context-label">Model:</span>
      <span
        class="generation-context-value model-bar-value"
        :class="{ 'model-bar-value-custom': badge }"
      >
        <span class="model-bar-name" :title="modelTitle">{{ displayName }}</span>
        <span v-if="badge" class="model-bar-custom-badge" :title="badge.title"
          >{{ badge.label }}<span class="sr-only"> model at {{ badge.title }}</span></span
        >
        <span class="model-bar-metadata">
          <span class="model-bar-reasoning">Reasoning: {{ effectiveReasoning }}</span>
          <span class="model-bar-health">Health: {{ healthText }}</span>
        </span>
      </span>
    </span>
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { prettyModelLabels } from "../../utils/modelNames";
import { customModelBadge } from "../../utils/customModelBadge";
import type { Model } from "../../types";
import { modelHealthText } from "../../services/modelHealth";
import { reasoningLevelLabel } from "./thinkingLevel";

const props = withDefaults(
  defineProps<{
    model?: string | null;
    // Every distinct model the generation actually ran, first-seen order (the
    // first is the starting model). When it holds more than one, the bar shows
    // "Mixed" instead of a single name.
    modelsUsed?: string[];
    models?: Model[];
    thinkingLevel?: string | null;
    healthRevision?: number;
  }>(),
  { models: () => [], modelsUsed: () => [] },
);

// Resolve the models[] entry for this bar. The bar's `model` is often the
// provider API name recorded in usage data (e.g. "claude-opus-4-8"), while the
// models list is keyed by Shelley id (e.g. "claude-opus-4.8"). Match exactly
// first, then tolerate the dot/dash spelling difference so both the display
// name and the reasoning default resolve.
const norm = (s: string) => s.replace(/\./g, "-");
const labels = computed(() => prettyModelLabels(props.models));
function resolveDisplayName(want: string | null | undefined): string | null | undefined {
  if (!want) return want;
  const obj =
    props.models.find((m) => m.id === want) || props.models.find((m) => norm(m.id) === norm(want));
  if (!obj) return want;
  return labels.value.get(obj.id) || want;
}

const modelObj = computed(() => {
  const want = props.model;
  if (!want) return undefined;
  return (
    props.models.find((m) => m.id === want) || props.models.find((m) => norm(m.id) === norm(want))
  );
});

const badge = computed(() => (isMixed.value ? null : customModelBadge(modelObj.value)));

// A generation that ran more than one model (via a mid-generation /model
// switch) shows "Mixed"; the full list is on hover. Otherwise show the single
// model's display name.
const isMixed = computed(() => props.modelsUsed.length > 1);
const displayName = computed(() => (isMixed.value ? "Mixed" : resolveDisplayName(props.model)));
const modelTitle = computed(() =>
  isMixed.value
    ? props.modelsUsed.map((m) => resolveDisplayName(m)).join(" \u2192 ")
    : (resolveDisplayName(props.model) ?? undefined),
);

// The reasoning badge is always shown so a conversation never hides how much
// thinking it actually uses. Resolve the sentinel to a concrete model default
// whenever possible and name the provider fallback when it is unknowable.
const effectiveReasoning = computed(() => reasoningLevelLabel(props.thinkingLevel, modelObj.value));

const healthText = computed(() => {
  void props.healthRevision;
  return modelHealthText(modelObj.value?.id || props.model || "");
});
</script>
