import { watch, type Ref } from "vue";
import type { Message, QueuedMessage } from "../../types";
import { messageSource } from "../../utils/messageSource";
import { backgroundJobOutcomeAnnouncement } from "../components/tools/bashToolA11y";
import type { A11yPoliteness } from "../../services/a11yAnnouncer";

// Speaks a background job's end (exit status, or lost) when it arrives in the
// open conversation: queued while a turn runs, or recorded. Only outcomes
// recorded after the conversation was opened count, so history, a backfill or
// a card remounting while scrolling stays silent; queued and recorded copies
// of one outcome share a job id and are spoken once.
export function watchJobOutcomeSpeech(
  conversationId: Ref<string | null>,
  messages: Ref<Message[]>,
  queued: Ref<QueuedMessage[]>,
  speak: (text: string, politeness: A11yPoliteness) => void,
) {
  let openedAt = Date.now();
  const spoken = new Set<string>();
  watch(conversationId, () => {
    openedAt = Date.now();
    spoken.clear();
  });
  watch(
    [messages, queued],
    ([rows, queue]) => {
      // Rows are in order: walk back from the newest and stop at history.
      const recent: (Message | QueuedMessage)[] = [];
      for (let i = rows.length - 1; i >= 0 && Date.parse(rows[i].created_at) >= openedAt; i--) {
        recent.unshift(rows[i]);
      }
      for (const item of [...recent, ...queue]) {
        if (Date.parse(item.created_at) < openedAt) continue;
        const source = messageSource(item.user_data);
        if (!source || !("backgroundJobId" in source) || !source.outcome) continue;
        if (spoken.has(source.backgroundJobId)) continue;
        spoken.add(source.backgroundJobId);
        const said = backgroundJobOutcomeAnnouncement(source.outcome);
        if (said) speak(said.text, said.politeness);
      }
    },
    { immediate: true },
  );
}
