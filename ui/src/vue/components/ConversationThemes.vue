<!-- A conversation's chapters under its drawer row while search is open: links
     that open the conversation where each chapter starts. It sits beside the
     row, not inside it, because the row is itself a link. -->
<template>
  <ol class="conversation-themes-list" :aria-label="`Chapters in ${conversationTitle}`">
    <li v-for="chapter in chapters" :key="chapter.message_id">
      <a
        :href="chapterHref(chapter)"
        :class="{
          'conversation-chapter-match': chapterMatchScore(chapter.title, searchText) > 0,
        }"
        @click="onLinkClick($event, chapter)"
      >
        <template v-for="(segment, i) in chapterSearchSegments(chapter.title, searchText)" :key="i">
          <mark v-if="segment.mark" class="conversation-snippet-mark">{{ segment.text }}</mark>
          <template v-else>{{ segment.text }}</template>
        </template>
      </a>
    </li>
  </ol>
</template>

<script setup lang="ts">
import { fragmentForMessage } from "../../utils/locationFragment";
import { chapterMatchScore, chapterSearchSegments, type Chapter } from "../../utils/chapterSearch";

const props = defineProps<{
  conversationId: string;
  conversationSlug?: string | null;
  conversationTitle: string;
  chapters: Chapter[];
  searchText: string;
}>();

function chapterHref(chapter: Chapter): string {
  return `/c/${encodeURIComponent(props.conversationSlug || props.conversationId)}#${fragmentForMessage(chapter.message_id)}`;
}

// Open in place, the way conversation links do; modified clicks keep the
// browser's own behaviour.
function onLinkClick(event: MouseEvent, chapter: Chapter) {
  if (
    event.defaultPrevented ||
    event.button !== 0 ||
    event.metaKey ||
    event.ctrlKey ||
    event.shiftKey ||
    event.altKey
  )
    return;
  event.preventDefault();
  window.history.pushState({}, "", chapterHref(chapter));
  window.dispatchEvent(new PopStateEvent("popstate"));
}
</script>
