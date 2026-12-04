// The open conversation's chapters, behind the conversation-chapters flag:
// nothing is fetched while it is off. Loaded when the conversation opens and
// again when the server reports a new index for it
// ("shelley-chapters-updated", from the global stream).
import { computed, onUnmounted, ref, watch, type ComputedRef, type InjectionKey } from "vue";
import { api } from "../../services/api";
import type { Chapter } from "../../utils/chapterSearch";
import { useFeatureFlag } from "./featureFlags";

// Chapter titles by the message each chapter starts at, for the transcript's
// headings.
export const chapterTitlesKey: InjectionKey<ComputedRef<Map<string, string>>> =
  Symbol("chapterTitles");

export function useConversationChapters(conversationId: () => string | null | undefined) {
  const enabled = useFeatureFlag("conversation-chapters");
  const chapters = ref<Chapter[]>([]);
  const error = ref("");
  let seq = 0;

  async function load() {
    const id = conversationId();
    const mine = ++seq;
    if (!enabled.value || !id) return;
    try {
      const loaded = await api.getConversationChapters(id);
      if (mine !== seq) return;
      chapters.value = loaded;
      error.value = "";
    } catch (cause) {
      if (mine !== seq) return;
      error.value = cause instanceof Error ? cause.message : String(cause);
    }
  }

  watch(
    [conversationId, enabled],
    () => {
      chapters.value = [];
      error.value = "";
      void load();
    },
    { immediate: true },
  );

  function onUpdated(event: Event) {
    if ((event as CustomEvent<string>).detail === conversationId()) void load();
  }
  window.addEventListener("shelley-chapters-updated", onUpdated);
  onUnmounted(() => window.removeEventListener("shelley-chapters-updated", onUpdated));

  const titles = computed(
    () => new Map(chapters.value.map((chapter) => [chapter.message_id, chapter.title])),
  );
  return { chapters, error, titles };
}
