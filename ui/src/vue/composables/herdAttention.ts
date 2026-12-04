// Herd members that need attention, from the global stream. The app speaks
// each new mark once here, so the Herds page only refreshes and never speaks
// these itself.
import { computed, ref } from "vue";
import type { HerdAttention, HerdAttentionItem } from "../../generated-types";
import { announceA11y } from "../../services/a11yAnnouncer";
import { getHerdAnnouncementsMuted } from "../../services/a11yPreferences";
import { herdAttentionAnnouncement } from "../../utils/herdAttention";

const items = ref<HerdAttentionItem[]>([]);
/** Bumped on every frame, so a view can refresh when marks change. */
const revision = ref(0);

export function applyHerdAttention(status: HerdAttention) {
  items.value = status.items ?? [];
  revision.value++;
  if (!status.transition || getHerdAnnouncementsMuted()) return;
  const { text, politeness } = herdAttentionAnnouncement(status.transition);
  announceA11y(text, politeness);
}

export function useHerdAttention() {
  return { items, revision, count: computed(() => items.value.length) };
}
