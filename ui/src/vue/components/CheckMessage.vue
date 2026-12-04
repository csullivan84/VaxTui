<!-- Sub-component of Message.vue. Renders a /check second reader's reply
     (server/check.go). It is spoken once as it arrives (ChatInterface
     announces new check rows), so it is a plain labelled block here, not a
     live region. User-visible only; never sent to the LLM. -->
<template>
  <div
    class="message message-check"
    :class="{ 'message-check-failed': check.failed }"
    data-testid="message-check"
  >
    <h2 class="sr-only">Second reader</h2>
    <div class="message-content whitespace-pre-wrap break-words">{{ check.text }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import type { Message } from "../../types";
import { checkMessage } from "../../utils/checkMessage";

const props = defineProps<{ message: Message }>();
const check = computed(() => checkMessage(props.message));
</script>

<style scoped>
.message-check {
  border-left: 3px solid var(--color-border-strong, currentColor);
  padding: 0.25rem 0.75rem;
}
.message-check-failed {
  border-left-color: var(--color-danger, #b00020);
}
</style>
