import { api } from "../../services/api";
import { announceA11y } from "../../services/a11yAnnouncer";
import { focusMessageInputAfterSelection } from "../../utils/focusMessageInput";
import { navigateToConversationSlug } from "./subagentLive";

// A notice's next step: a new draft holding a message the user edits and
// sends, or not. Says so, and puts focus in the composer that holds it.
// onCreated runs only once the draft exists (a notice closes its panel there),
// so a failure stays visible where the user asked for it.
export async function openEditableDraft(
  draft: string,
  options: { cwd?: string; onCreated?: () => void } = {},
): Promise<void> {
  const created = await api.createDraft({ draft, cwd: options.cwd });
  options.onCreated?.();
  navigateToConversationSlug(encodeURIComponent(created.conversation_id));
  announceA11y("New draft opened with a message to edit. Nothing was sent.");
  focusMessageInputAfterSelection();
}
