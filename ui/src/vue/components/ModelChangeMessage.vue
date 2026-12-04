<!-- Sub-component of Message.vue. Renders a "modelchange" marker: recorded
     when a conversation's settings change (the model picker, /model, a profile
     switch, the tools modal, the Compact in Place button), or the /model
     command's informational output. User-visible only; never sent to the LLM.

     A settings change gets chips for what changed: the profile, old → new
     model, reasoning, tools turned on (+) and off (−), the compaction nudge,
     and the system prompt. Purely informational output (bare /model status,
     errors, "already using") falls back to the plain text notice. -->
<template>
  <!-- A settings change is spoken once, as it arrives (ChatInterface
       announces new markers), so a conversation that loads with many of them
       stays quiet. Reading the transcript finds the same sentence here; the
       chips are for the eye. -->
  <div
    v-if="isSwitch"
    :class="[
      'message',
      'message-gitinfo',
      'msg-modelchange-container',
      'msg-modelchange-switch',
      { 'msg-profile-mention-boundary': profileMentionPhase },
    ]"
    data-testid="message-modelchange"
  >
    <span class="sr-only">{{ switchAnnouncement }}</span>
    <span v-if="!profileMentionPhase" class="msg-modelchange-icon" aria-hidden="true">🤖</span>
    <span v-if="data.profile_to" class="msg-modelchange-group" aria-hidden="true">
      <span class="msg-modelchange-label">{{ profileLabel }}</span>
      <span class="msg-modelchange-chip msg-modelchange-to">{{ data.profile_to }}</span>
    </span>
    <span v-if="modelChanged" class="msg-modelchange-group" aria-hidden="true">
      <span class="msg-modelchange-chip msg-modelchange-from">{{ fromName }}</span>
      <span class="msg-modelchange-arrow">→</span>
      <span class="msg-modelchange-chip msg-modelchange-to">{{ toName }}</span>
    </span>
    <span v-if="data.reasoning_to" class="msg-modelchange-group" aria-hidden="true">
      <span class="msg-modelchange-label">reasoning</span>
      <span class="msg-modelchange-chip">{{ data.reasoning_to }}</span>
    </span>
    <span v-if="tools.length" class="msg-modelchange-group" aria-hidden="true">
      <span class="msg-modelchange-label">tools</span>
      <span
        v-for="tool in tools"
        :key="tool.name"
        :class="`msg-modelchange-chip msg-modelchange-tool-${tool.on ? 'on' : 'off'}`"
        >{{ tool.on ? "+" : "−" }}{{ tool.name }}</span
      >
    </span>
    <span v-if="data.compact_nudge_tokens" class="msg-modelchange-group" aria-hidden="true">
      <span class="msg-modelchange-label">compaction nudge</span>
      <span class="msg-modelchange-chip">{{ data.compact_nudge_tokens / 1000 }}k</span>
    </span>
    <span
      v-if="data.cache_keep_warm_minutes !== undefined"
      class="msg-modelchange-group"
      aria-hidden="true"
    >
      <span class="msg-modelchange-label">keep cache warm</span>
      <span class="msg-modelchange-chip">{{
        data.cache_keep_warm_minutes ? `${data.cache_keep_warm_minutes} min` : "off"
      }}</span>
    </span>
    <span v-if="data.system_prompt_changed" class="msg-modelchange-chip" aria-hidden="true"
      >new system prompt</span
    >
  </div>
  <div
    v-else
    class="message message-gitinfo msg-modelchange-container"
    data-testid="message-modelchange"
    role="status"
    aria-live="polite"
    aria-atomic="true"
  >
    <span class="msg-modelchange-icon" aria-hidden="true">🤖</span>
    <span class="msg-modelchange-text">{{ text }}</span>
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import type { Message as MessageType } from "../../types";
import {
  isSettingsChange,
  modelChangeAnnouncement,
  modelChangeData,
  modelChangeName,
} from "../../utils/modelChange";

const props = defineProps<{ message: MessageType }>();

const data = computed(() => modelChangeData(props.message));
const text = computed(() => data.value.text || "Model changed");
const profileMentionPhase = computed(() => data.value.profile_mention_phase || "");
const profileLabel = computed(() =>
  profileMentionPhase.value === "start"
    ? "running as"
    : profileMentionPhase.value === "end"
      ? "back to"
      : "profile",
);
const modelChanged = computed(() => !!data.value.to);
const tools = computed(() => [
  ...(data.value.tools_on || []).map((name) => ({ name, on: true })),
  ...(data.value.tools_off || []).map((name) => ({ name, on: false })),
]);
const isSwitch = computed(() => isSettingsChange(data.value));
const fromName = computed(() => modelChangeName(data.value.from, data.value.from_display));
const toName = computed(() => modelChangeName(data.value.to, data.value.to_display));
const switchAnnouncement = computed(() => modelChangeAnnouncement(data.value));
</script>
