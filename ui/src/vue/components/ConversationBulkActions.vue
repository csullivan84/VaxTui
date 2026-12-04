<template>
  <div class="drawer-bulk-actions" role="toolbar" aria-label="Selected conversations">
    <input
      type="checkbox"
      :checked="allSelected"
      :indeterminate="selected.length > 0 && !allSelected"
      :disabled="busy"
      :aria-label="`Select all ${all.length} matching conversations`"
      data-testid="bulk-select-all"
      @change="$emit('toggle-all')"
    />
    <span class="text-sm drawer-bulk-count">{{ selected.length }} selected</span>
    <Button
      ref="tagsButton"
      icon="pi pi-tags"
      class="btn-icon"
      text
      severity="secondary"
      aria-label="Tag selected conversations"
      aria-haspopup="dialog"
      :aria-expanded="tagsOpen"
      v-tooltip.top="'Tags'"
      v-aria-disabled="!selected.length || busy"
      @click="openTags"
    />
    <Button
      :icon="archivedOnly ? 'pi pi-undo' : 'pi pi-inbox'"
      class="btn-icon"
      text
      severity="secondary"
      :aria-label="
        archivedOnly ? 'Restore selected conversations' : 'Archive selected conversations'
      "
      v-tooltip.top="archivedOnly ? 'Restore' : 'Archive'"
      v-aria-disabled="!selected.length || busy"
      @click="$emit('archive')"
    />
    <Button
      icon="pi pi-times"
      class="btn-icon"
      text
      severity="secondary"
      aria-label="Cancel selection"
      v-tooltip.top="'Cancel selection'"
      :disabled="busy"
      @click="$emit('cancel')"
    />
  </div>
  <Popover
    ref="tagPopover"
    :pt="{
      root: {
        class: 'drawer-bulk-popover',
        role: 'dialog',
        'aria-label': `Tags on ${selected.length} conversations`,
      },
    }"
    @show="onTagsShow"
    @hide="onTagsHide"
  >
    <form ref="tagForm" @submit.prevent="addTag">
      <div class="text-sm">Tags on {{ selected.length }} conversations</div>
      <div class="text-secondary text-xs">A dash means some. Untouched tags stay unchanged.</div>
      <div class="tag-filter-options">
        <label v-for="tag in tagOptions" :key="tag" class="tag-filter-option">
          <input
            type="checkbox"
            :checked="tagChecked(tag)"
            :indeterminate="tagMixed(tag)"
            :aria-label="tagLabel(tag)"
            :disabled="busy"
            @change="changes[tag] = ($event.target as HTMLInputElement).checked"
          />
          <span class="tag-filter-option-name" aria-hidden="true">#{{ tag }}</span>
          <span class="text-secondary" aria-hidden="true"
            >{{ tagCount(tag) }}/{{ selected.length }}</span
          >
        </label>
      </div>
      <div class="conversation-tag-inline-form drawer-bulk-new-tag">
        <span class="conversation-tag-hash" aria-hidden="true">#</span>
        <input
          v-model="newTag"
          class="conversation-tag-inline-input"
          placeholder="New tag…"
          aria-label="New tag"
          v-aria-disabled="busy"
        />
        <Button
          label="Add"
          type="submit"
          text
          size="small"
          severity="secondary"
          v-aria-disabled="busy || !newTag.trim()"
        />
      </div>
      <div class="drawer-bulk-popover-actions">
        <Button
          label="Cancel"
          text
          size="small"
          severity="secondary"
          :disabled="busy"
          @click="tagPopover?.hide()"
        />
        <Button
          label="Apply tags"
          text
          size="small"
          severity="secondary"
          v-aria-disabled="busy"
          @click="applyTags"
        />
      </div>
    </form>
  </Popover>
</template>

<script setup lang="ts">
import { vAriaDisabled } from "../utils/ariaDisabled";
import { computed, nextTick, ref } from "vue";
import Button from "primevue/button";
import Popover from "primevue/popover";
import type { Conversation } from "../../types";
import { announceA11y } from "../../services/a11yAnnouncer";
import { parseTags } from "./conversationDrawerShared";

const props = defineProps<{
  selected: Conversation[];
  all: Conversation[];
  allSelected: boolean;
  archivedOnly: boolean;
  busy: boolean;
  applyTags: (changes: Record<string, boolean>) => Promise<boolean>;
}>();
defineEmits<{
  (e: "toggle-all"): void;
  (e: "cancel"): void;
  (e: "archive"): void;
}>();
const tagPopover = ref<InstanceType<typeof Popover> | null>(null);
const tagsButton = ref<{ $el?: HTMLElement } | null>(null);
const tagForm = ref<HTMLFormElement | null>(null);
const tagsOpen = ref(false);
const changes = ref<Record<string, boolean>>({});
const newTag = ref("");
const tagOptions = computed(() =>
  [...new Set([...props.all.flatMap(parseTags), ...Object.keys(changes.value)])].sort(),
);
const tagCount = (tag: string) => props.selected.filter((c) => parseTags(c).includes(tag)).length;
const tagChecked = (tag: string) => changes.value[tag] ?? tagCount(tag) === props.selected.length;
const tagMixed = (tag: string) =>
  !(tag in changes.value) && tagCount(tag) > 0 && tagCount(tag) < props.selected.length;
// The visual dash and "2/5" say the same thing a screen reader needs in words.
function tagLabel(tag: string): string {
  if (tag in changes.value)
    return `#${tag}, ${changes.value[tag] ? "add to all" : "remove from all"}`;
  return `#${tag}, on ${tagCount(tag)} of ${props.selected.length}`;
}

function openTags(event: Event) {
  changes.value = {};
  newTag.value = "";
  tagPopover.value?.toggle(event);
}
async function onTagsShow() {
  tagsOpen.value = true;
  await nextTick();
  tagForm.value?.querySelector<HTMLInputElement>("input:not([disabled])")?.focus();
}
function onTagsHide() {
  tagsOpen.value = false;
  const active = document.activeElement;
  if (!active || active === document.body || active.closest(".drawer-bulk-popover")) {
    tagsButton.value?.$el?.focus();
  }
}
function addTag() {
  const tag = newTag.value.trim().replace(/^#+/, "");
  if (!tag) return;
  changes.value[tag] = true;
  newTag.value = "";
  announceA11y(`#${tag} will be added.`);
}
async function applyTags() {
  addTag();
  if (await props.applyTags({ ...changes.value })) tagPopover.value?.hide();
}
</script>
