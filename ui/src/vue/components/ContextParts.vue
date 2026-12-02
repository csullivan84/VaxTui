<!-- What fills the context: the last model request's prompt split into the
     system prompt, tool definitions and conversation, as plain text so a
     screen reader reads it as a list. Shown in the context usage popup. -->
<template>
  <section class="context-parts" :aria-labelledby="headingId" data-testid="context-parts">
    <div :id="headingId" class="tool-label">What fills the context</div>
    <p v-if="error" class="token-cost-graph-note">{{ error }}</p>
    <template v-else-if="lines">
      <ul v-if="lines.items.length > 0">
        <li v-for="item in lines.items" :key="item">{{ item }}</li>
      </ul>
      <p class="token-cost-graph-note">{{ lines.note }}</p>
    </template>
  </section>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref, useId } from "vue";
import { contextPartsApi } from "../../services/api";
import { contextPartsLines } from "../../utils/contextParts";

const props = defineProps<{ conversationId: string }>();

const headingId = useId();
const lines = ref<ReturnType<typeof contextPartsLines> | null>(null);
const error = ref("");
const abort = new AbortController();

onMounted(async () => {
  try {
    lines.value = contextPartsLines(await contextPartsApi.get(props.conversationId, abort.signal));
  } catch (e) {
    if (!abort.signal.aborted) error.value = e instanceof Error ? e.message : String(e);
  }
});
onUnmounted(() => abort.abort());
</script>
