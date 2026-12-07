<!-- Collapsible tool body that keeps plain-text output in the accessibility
     tree when visually collapsed. Sighted users expand to see the visual slot;
     screen readers always get a labeled <pre> region when collapsed. -->
<template>
  <!-- A collapsed card's summary for sighted readers; assistive tech reads it
       first inside the region below instead. -->
  <div v-if="!expanded && summary" class="tool-result-summary-row" aria-hidden="true">
    {{ summary }}
  </div>

  <!-- Collapsed: still navigable for assistive tech -->
  <div
    v-if="!expanded && plainText"
    class="sr-only"
    role="region"
    :aria-label="label"
    data-testid="tool-output-sr"
  >
    <p v-if="summary" class="tool-result-summary-line" data-testid="tool-result-summary">
      {{ summary }}
    </p>
    <pre class="tool-code">{{ plainText }}</pre>
  </div>

  <!-- Expanded: visual details (lazy-mounted on first expand, v-show thereafter) -->
  <div
    v-if="hasEverExpanded"
    v-show="expanded"
    ref="bodyRef"
    :id="bodyId"
    :class="bodyClass"
    role="region"
    :aria-label="label"
    data-testid="tool-details-accessible"
  >
    <p v-if="summary" class="tool-result-summary-line" data-testid="tool-result-summary">
      {{ summary }}
    </p>
    <slot />
  </div>
</template>

<script setup lang="ts">
import { nextTick, ref, watch } from "vue";

const props = withDefaults(
  defineProps<{
    expanded: boolean;
    label: string;
    /** Full text kept available when collapsed (command output, JSON, raw diff, …). */
    plainText?: string;
    /** One line read first in both states, e.g. "Summary: 3 lines, failed". */
    summary?: string;
    bodyClass?: string;
    bodyId?: string;
  }>(),
  {
    plainText: "",
    summary: "",
    bodyClass: "tool-details",
    bodyId: undefined,
  },
);

const bodyRef = ref<HTMLElement | null>(null);
const hasEverExpanded = ref(props.expanded);

// Pointer activation of a nested chevron can move focus onto that
// presentation-only element. Once expansion settles, restore the single useful
// tab stop: the card header button that owns aria-expanded.
watch(
  () => props.expanded,
  async (expanded) => {
    if (!expanded) return;
    hasEverExpanded.value = true;
    const active = document.activeElement as HTMLElement | null;
    if (!active?.closest(".tool-header, .patch-tool-header, .bash-tool-header, .browser-tool-header, .screenshot-tool-header, .think-tool-header, .keyword-search-tool-header, .change-dir-tool-header")) {
      return;
    }
    await nextTick();
    const owner = bodyRef.value?.parentElement?.querySelector<HTMLElement>(
      'button[aria-expanded="true"], [role="button"][aria-expanded="true"]',
    );
    owner?.focus();
  },
);
</script>
