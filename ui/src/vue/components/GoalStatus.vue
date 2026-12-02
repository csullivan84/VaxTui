<!-- The status bar's goal line: "Goal: <objective>. Active, turn 3 of 25." Plain
     text in the Agent status group, so VoiceOver reads it there; changes worth
     hearing (accepted, not accepted, paused) are announced by ChatInterface
     (useGoalAnnouncements), not by this line, which renders twice (desktop
     status bar and mobile controls row). -->
<template>
  <span v-if="line" class="status-message status-goal" data-testid="goal-status">{{ line }}</span>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { conversationGoal, goalStatusLine } from "../../utils/goalStatus";

const props = defineProps<{ conversation?: { conversation_options?: string } | null }>();

const line = computed(() => goalStatusLine(conversationGoal(props.conversation)));
</script>
