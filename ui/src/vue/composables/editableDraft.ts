import { api } from "../../services/api";
import { announceA11y } from "../../services/a11yAnnouncer";
import { focusMessageInputAfterSelection } from "../../utils/focusMessageInput";
import { navigateToConversationSlug } from "./subagentLive";

// A notice's next step: a new draft holding a message the user edits and
// sends, or not. Says so, and puts focus in the composer that holds it.
export async function openEditableDraft(draft: string, cwd?: string): Promise<void> {
  const created = await api.createDraft({ draft, cwd });
  navigateToConversationSlug(encodeURIComponent(created.conversation_id));
  announceA11y("New draft opened with a message to edit. Nothing was sent.");
  focusMessageInputAfterSelection();
}
