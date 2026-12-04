// MCP server status changes from the global stream. The app speaks them here,
// once, whether or not the MCP pane is open; the pane only reloads its list.
import { ref } from "vue";
import type { McpServerStatusEvent } from "../../generated-types";
import { announceA11y } from "../../services/a11yAnnouncer";
import { mcpStatusAnnouncement } from "../../utils/mcpStatus";

/** Bumped on every change, so an open pane can reload its list. */
const revision = ref(0);

export function applyMcpServerStatus(event: McpServerStatusEvent) {
  revision.value++;
  const said = mcpStatusAnnouncement(event);
  if (said) announceA11y(said.text, said.politeness);
}

export function useMcpStatusRevision() {
  return revision;
}
