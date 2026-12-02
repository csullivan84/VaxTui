<!-- A goal notice (see server/goal.go): Shelley's message to the agent about the
     conversation's /goal — set, continue, not accepted yet, resumed, stopped. A
     user-role row the user didn't type, so it renders as a status line, with
     the exact text the agent read behind it. -->
<template>
  <details
    class="msg-compaction-event"
    data-testid="message-goal-notice"
    :data-goal-notice="notice.kind"
  >
    <summary class="message message-gitinfo msg-distill-container msg-compaction-event-header">
      <span aria-hidden="true">🎯</span>
      <span class="msg-compaction-event-label">{{ notice.text }}</span>
      <ToolChevron :expanded="false" />
    </summary>
    <div class="msg-compaction-event-body">
      <div class="tool-label">Sent to the agent</div>
      <pre class="msg-context-nudge-index">{{ notice.sent }}</pre>
    </div>
  </details>
</template>

<script setup lang="ts">
import type { GoalNotice } from "../../types";
import ToolChevron from "./tools/ToolChevron.vue";

defineProps<{ notice: GoalNotice }>();
</script>
