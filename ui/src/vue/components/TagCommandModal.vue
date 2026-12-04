<!-- The /tag editor: the conversation's tags, a field to add one, and, when
     suggestions are on, a button that asks the background model for up to two.
     Save sends only what changed, as edits to the stored tags. -->
<template>
  <Modal :is-open="true" :title="t('editTags')" @close="close">
    <div class="tag-command-form">
      <ul v-if="tags.length" ref="listRef" class="conversation-tags" aria-label="Tags">
        <li
          v-for="(tag, index) in tags"
          :key="tag"
          class="conversation-tag conversation-tag-removable"
        >
          <span class="conversation-tag-hash" aria-hidden="true">#</span>
          <span class="conversation-tag-text">{{ tag }}</span>
          <small v-if="suggested.has(tag)">suggested</small>
          <button
            type="button"
            class="conversation-tag-remove"
            :aria-label="`${t('removeTag')}: ${tag}`"
            :disabled="saving"
            @click="remove(index)"
          >
            <i class="pi pi-times" aria-hidden="true" />
          </button>
        </li>
      </ul>
      <p v-else class="tag-command-empty">No tags yet.</p>
      <form class="tag-command-entry" @submit.prevent="addFromField">
        <input
          ref="inputRef"
          v-model="input"
          aria-label="New tag"
          placeholder="Add a tag…"
          :disabled="saving"
        />
        <Button
          type="submit"
          label="Add"
          severity="secondary"
          outlined
          :disabled="saving || !input.trim()"
        />
      </form>
      <p v-if="error" class="error-line" role="alert">{{ error }}</p>
    </div>
    <template #footer>
      <!-- Busy buttons stay enabled and say aria-disabled, so the one just
           pressed keeps focus; their handlers ignore presses while busy. -->
      <Button
        v-if="suggestionsOn"
        class="tag-command-suggest"
        :label="generating ? 'Suggesting…' : 'Suggest tags'"
        severity="secondary"
        text
        :icon="generating ? 'pi pi-spin pi-spinner' : undefined"
        :aria-disabled="generating || saving ? 'true' : undefined"
        @click="suggest"
      />
      <Button :label="t('cancel')" text severity="secondary" :disabled="saving" @click="close" />
      <Button
        :label="t('save')"
        :icon="saving ? 'pi pi-spin pi-spinner' : undefined"
        :aria-disabled="saving || generating ? 'true' : undefined"
        @click="save"
      />
    </template>
  </Modal>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref, watch } from "vue";
import Button from "primevue/button";
import { api } from "../../services/api";
import { announceA11y } from "../../services/a11yAnnouncer";
import type { Conversation } from "../../types";
import { foldTag } from "../../utils/tagFilter";
import { diffTags } from "../../utils/tagCommand";
import { useFeatureFlag } from "../composables/featureFlags";
import { useI18n } from "../composables/i18n";
import Modal from "./Modal.vue";

const { t } = useI18n();
const props = defineProps<{ conversationId: string; initialTags: string[]; knownTags: string[] }>();
const emit = defineEmits<{ close: []; saved: [conversation: Conversation] }>();
const suggestionsOn = useFeatureFlag("name-and-tag-suggestions");
const tags = ref([...props.initialTags]);
const suggested = ref(new Set<string>());
const input = ref("");
const inputRef = ref<HTMLInputElement | null>(null);
const listRef = ref<HTMLElement | null>(null);
const generating = ref(false);
const saving = ref(false);
const error = ref("");
let generation: AbortController | undefined;

// The editor opens in the New tag field, ready to type a tag.
watch(inputRef, (field, before) => {
  if (!before) field?.focus();
});

function close() {
  if (!saving.value) emit("close");
}
onBeforeUnmount(() => generation?.abort());

function add() {
  const tag = input.value.trim().replace(/^#+/, "").trim();
  input.value = "";
  if (!tag) return;
  if (tags.value.some((current) => foldTag(current) === foldTag(tag))) {
    announceA11y(`${tag} is already a tag.`);
    return;
  }
  tags.value.push(tag);
  announceA11y(`Added ${tag}.`);
}

// Add empties the field, which disables the Add button, so focus goes back
// to the field for the next tag.
function addFromField() {
  add();
  inputRef.value?.focus();
}

// Removing a tag deletes the focused button, so focus moves to the next
// tag's remove button, or the new tag field after the last one.
async function remove(index: number) {
  const [tag] = tags.value.splice(index, 1);
  suggested.value.delete(tag);
  announceA11y(`Removed ${tag}.`);
  await nextTick();
  const buttons = listRef.value?.querySelectorAll<HTMLButtonElement>(".conversation-tag-remove");
  (buttons?.[Math.min(index, buttons.length - 1)] ?? inputRef.value)?.focus();
}

async function suggest() {
  if (generating.value || saving.value) return;
  const controller = new AbortController();
  generation = controller;
  generating.value = true;
  error.value = "";
  announceA11y("Finding tags…");
  try {
    const result = await api.suggestConversationTags(
      props.conversationId,
      tags.value,
      props.knownTags,
      controller.signal,
    );
    if (controller.signal.aborted) return;
    const held = new Set(tags.value.map(foldTag));
    const added: string[] = [];
    for (const tag of result) {
      const key = foldTag(tag);
      if (!key || held.has(key)) continue;
      held.add(key);
      tags.value.push(tag);
      suggested.value.add(tag);
      added.push(tag);
    }
    announceA11y(
      added.length ? `Suggested ${added.join(" and ")}. Save to keep.` : "No new tags suggested.",
    );
  } catch (err) {
    if (!controller.signal.aborted) error.value = err instanceof Error ? err.message : String(err);
  } finally {
    generation = undefined;
    generating.value = false;
  }
}

async function save() {
  if (saving.value || generating.value) return;
  add();
  const edits = diffTags(props.initialTags, tags.value);
  if (!edits.length) {
    close();
    return;
  }
  saving.value = true;
  error.value = "";
  try {
    emit("saved", await api.editConversationTags(props.conversationId, edits));
    announceA11y("Tags saved.");
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err);
  } finally {
    saving.value = false;
  }
}
</script>
