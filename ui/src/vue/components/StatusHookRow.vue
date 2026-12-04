<template>
  <div
    v-if="visible && stale"
    class="status-hook-row"
    aria-hidden="true"
    data-testid="status-bar-hook"
  >
    &nbsp;
  </div>
  <div
    v-else-if="visible"
    role="group"
    aria-label="Status hook"
    :class="['status-hook-row', { 'status-hook-row-error': status?.error }]"
    :style="status?.error ? undefined : { backgroundColor: status?.bgcolor, color: status?.color }"
    data-testid="status-bar-hook"
  >
    <template v-if="status?.error">
      <button
        ref="errorTrigger"
        type="button"
        class="status-hook-item-control status-hook-item-action"
        aria-haspopup="dialog"
        :aria-expanded="errorOpen"
        :aria-controls="errorOpen ? errorId : undefined"
        title="Show error details"
        @click="errorPopover?.toggle($event)"
      >
        Status hook failed
      </button>
      <Popover
        ref="errorPopover"
        :pt="{
          root: {
            id: errorId,
            class: 'status-hook-error-popover',
            'aria-label': 'Status hook error',
          },
        }"
        @show="onErrorShow"
        @hide="onErrorHide"
      >
        <pre ref="errorDetails" class="status-hook-error-details" tabindex="-1" autofocus>{{
          status.error
        }}</pre>
      </Popover>
    </template>
    <div v-else class="status-hook-items">
      <template v-for="(item, i) in items" :key="i">
        <slot v-if="item.action === 'open_models'" name="open_models" :item="item" />
        <template v-else>
          <component
            :is="item.href ? 'a' : item.action ? 'button' : 'span'"
            :type="item.action && !item.href ? 'button' : undefined"
            :href="item.href"
            :target="item.href ? '_blank' : undefined"
            :rel="item.href ? 'noopener noreferrer' : undefined"
            :class="[
              'status-hook-item',
              { 'status-hook-item-control status-hook-item-action': item.action || item.href },
            ]"
            :style="{ backgroundColor: item.bgcolor, color: item.color }"
            :title="item.title || item.body"
            @click="item.action && item.action !== 'open_url' && emit('action', item)"
          >
            <template v-if="item.action || item.href">{{ item.body }}</template>
            <template v-for="(part, j) in item.parts" v-else :key="j">
              <a
                v-if="part.type === 'link'"
                :href="part.href"
                target="_blank"
                rel="noopener noreferrer"
                class="text-link"
                >{{ part.content }}</a
              >
              <template v-else>{{ part.content }}</template>
            </template>
          </component>
        </template>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from "vue";
import Popover from "primevue/popover";
import type { StatusBar, StatusBarItem } from "../../services/api";
import { focusMessageInputIfUnfocused } from "../../utils/focusMessageInput";
import {
  localhostLinkOptionsFromInit,
  parseLinks,
  rewriteLocalhostLink,
} from "../../utils/linkify";

const props = defineProps<{
  status: StatusBar | null;
  stale: boolean;
}>();
const emit = defineEmits<{
  action: [item: StatusBarItem];
}>();
const errorPopover = ref<InstanceType<typeof Popover>>();
const errorOpen = ref(false);
const errorId = useId();
const errorTrigger = ref<HTMLButtonElement>();
const errorDetails = ref<HTMLElement>();

// The details take focus (autofocus, which Popover honours on show), so a
// screen reader reads them, and give it back to the button when they close.
async function onErrorShow() {
  errorOpen.value = true;
  await nextTick();
  // Placed before the error text had its final size; place it again so a
  // long error still fits on screen.
  errorPopover.value?.alignOverlay();
}
function onErrorHide() {
  errorOpen.value = false;
  const active = document.activeElement;
  if (!active || active === document.body || errorDetails.value?.contains(active)) {
    errorTrigger.value?.focus();
  }
}

// A new status can take the error, its button and its open details away;
// focus there moves to the button if it is still there, else the composer.
watch([() => props.status?.error, () => props.stale], async () => {
  const active = document.activeElement;
  const hadFocus =
    !!active &&
    (active === errorTrigger.value || !!document.getElementById(errorId)?.contains(active));
  errorPopover.value?.hide();
  errorOpen.value = false;
  if (!hadFocus) return;
  await nextTick();
  if (errorTrigger.value?.isConnected) errorTrigger.value.focus();
  else focusMessageInputIfUnfocused();
});

const items = computed(() => {
  const links = localhostLinkOptionsFromInit();
  return (props.status?.items || []).map((item) => ({
    ...item,
    href: item.action === "open_url" ? rewriteLocalhostLink(item.args!.url!, links) : undefined,
    parts: item.action ? [] : parseLinks(item.body || "", links),
  }));
});
const visible = computed(() => !!props.status?.error || items.value.length > 0);
</script>
