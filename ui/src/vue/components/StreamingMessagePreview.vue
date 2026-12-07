<!-- Isolated live-streaming assistant message preview. Subscribes directly
     to messageStore's rAF-coalesced transient stream state so per-token deltas
     re-render only this component rather than all of ChatInterface.vue. -->
<template>
  <div v-if="showPreview || showThinking" class="message message-agent streaming-message">
    <div class="message-content" data-testid="message-content">
      <ThinkingContent v-if="showThinking" :thinking="streamingThinking" />
      <div
        v-if="showPreview && markdownMode === 'off'"
        class="whitespace-pre-wrap break-words"
      >
        <InlineText :text="streamingText" rewrite-localhost-links /><span
          class="streaming-cursor"
          >▊</span
        >
      </div>
      <div v-else-if="showPreview" class="streaming-markdown">
        <MarkdownContent
          :text="streamingText"
          rewrite-localhost-links
          defer-code-highlighting
        />
        <span class="streaming-cursor">▊</span>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from "vue";
import { messageStore } from "../../services/messageStore";
import type { MarkdownMode } from "../../services/settings";
import InlineText from "./InlineText.vue";
import MarkdownContent from "./MarkdownContent.vue";
import ThinkingContent from "./tools/ThinkingContent.vue";

const props = defineProps<{
  conversationId: string | null;
  active: boolean;
  markdownMode: MarkdownMode;
}>();

const emit = defineEmits<{
  (e: "first-content"): void;
  (e: "content-updated"): void;
}>();

const streamingText = ref("");
const streamingThinking = ref("");
let reportedFirstContent = false;
let unsub: (() => void) | null = null;

function syncFromStore(id: string) {
  const tr = messageStore.getTransient(id);
  if (streamingText.value !== tr.streamingText) {
    streamingText.value = tr.streamingText;
    if (!reportedFirstContent && tr.streamingText.trim()) {
      reportedFirstContent = true;
      emit("first-content");
    }
  }
  if (streamingThinking.value !== tr.streamingThinking) {
    streamingThinking.value = tr.streamingThinking;
  }
  if (!tr.streamingText && !tr.streamingThinking) {
    reportedFirstContent = false;
  }
}

watch(
  () => props.conversationId,
  (id) => {
    unsub?.();
    unsub = null;
    streamingText.value = "";
    streamingThinking.value = "";
    reportedFirstContent = false;
    if (!id) return;
    syncFromStore(id);
    unsub = messageStore.subscribeTransient(id, () => syncFromStore(id));
  },
  { immediate: true },
);

watch(
  () => props.active,
  (active) => {
    if (!active) reportedFirstContent = false;
  },
);

watch(
  [streamingText, streamingThinking],
  () => {
    if (props.active) emit("content-updated");
  },
  { flush: "post" },
);

onUnmounted(() => {
  unsub?.();
  unsub = null;
});

const showPreview = computed(() => props.active && !!streamingText.value);
const showThinking = computed(() => props.active && !!streamingThinking.value);
</script>
