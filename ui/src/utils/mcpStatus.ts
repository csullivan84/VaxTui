/** What VoiceOver hears, and the Status column shows, for an MCP server. */

import type { McpServerStatusEvent } from "../generated-types";
import type { McpStatus } from "../services/api";
import type { TranslationKeys } from "../i18n/types";

/** Changes worth hearing; routine connects and closes return null. */
export function mcpStatusAnnouncement(
  event: McpServerStatusEvent,
): { text: string; politeness: "polite" | "assertive" } | null {
  const name = event.server;
  switch (event.status) {
    case "signed_in":
      return { text: `Signed in to ${name}.`, politeness: "polite" };
    case "sign_in_failed":
      return { text: `Sign-in to ${name} failed: ${event.message ?? ""}`, politeness: "assertive" };
    case "sign_in_required": {
      const again = event.previous === "connected" || event.previous === "signed_in";
      return { text: `${name} needs sign-in${again ? " again" : ""}.`, politeness: "polite" };
    }
    case "signed_out":
      return { text: `Signed out of ${name}.`, politeness: "polite" };
    case "failed":
      if (event.previous === "failed") return null;
      return {
        text: `Could not connect to ${name}: ${event.message ?? ""}`,
        politeness: "assertive",
      };
    case "connected":
      if (event.previous !== "failed") return null;
      return { text: `Connected to ${name} again.`, politeness: "polite" };
  }
  return null;
}

const LABEL_KEYS: Record<McpStatus, keyof TranslationKeys> = {
  "": "mcpStatusNotConnected",
  connected: "mcpStatusConnected",
  failed: "mcpStatusFailed",
  signing_in: "mcpStatusSigningIn",
  signed_in: "mcpLoggedIn",
  sign_in_failed: "mcpStatusSignInFailed",
  sign_in_required: "mcpLoginRequired",
  signed_out: "mcpStatusSignedOut",
};

/** The translation key for the Status column's words. */
export function mcpStatusLabelKey(status: McpStatus | undefined): keyof TranslationKeys {
  return LABEL_KEYS[status ?? ""];
}
