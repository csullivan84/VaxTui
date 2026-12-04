import { watch, type Ref } from "vue";
import { runningWorkEndedAnnouncement } from "../components/statusAnnouncer";

// Says once that delegated work (background tasks, subagents) has all ended,
// when it ends after the foreground turn. Work that ends with the turn is
// covered by "Agent finished"; a conversation switch says nothing.
export function watchRunningWorkEnd(
  conversationId: Ref<string | null>,
  total: Ref<number>,
  agentWorking: Ref<boolean>,
  speak: (text: string) => void,
) {
  watch([conversationId, total, agentWorking], ([id, n, working], [prevId, prevN, prevWorking]) => {
    if (id !== prevId || working || prevWorking) return;
    if (prevN > 0 && n === 0) speak(runningWorkEndedAnnouncement().text);
  });
}
