<!-- The daily spend notice, from the warning (80 percent of the limit) on.
     App.vue speaks each level once a day; this only shows it, with a way to
     the setting and a dismiss that lasts for that level and day. -->
<template>
  <div
    class="resource-notice hook-health-notice"
    :class="{ 'resource-notice-critical': status.level === 'limit' }"
    data-testid="spend-notice"
  >
    <span class="resource-notice-icon" aria-hidden="true">$</span>
    <span class="resource-notice-text">{{ spendNoticeText(status) }}</span>
    <button type="button" class="resource-notice-link" @click="emit('manage')">
      Change the limit
    </button>
    <button
      type="button"
      class="btn-icon resource-notice-dismiss"
      aria-label="Dismiss spend notice"
      @click="emit('dismiss')"
    >
      ×
    </button>
  </div>
</template>

<script setup lang="ts">
import type { DailySpendStatus } from "../../generated-types";
import { spendNoticeText } from "../../utils/dailySpend";

defineProps<{ status: DailySpendStatus }>();
const emit = defineEmits<{ dismiss: []; manage: [] }>();
</script>
