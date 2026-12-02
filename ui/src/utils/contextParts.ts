import type { ContextPartsDTO } from "../services/api";
import { formatTokenCount } from "./tokenCostGraph";

// Plain-text lines for what fills the context: one per part, then where the
// numbers come from. Before any request there is nothing to split.
export function contextPartsLines(parts: ContextPartsDTO): { items: string[]; note: string } {
  if (parts.total === 0 || parts.parts.length === 0) {
    return { items: [], note: "Shown after the next model request." };
  }
  return {
    items: parts.parts.map((p) => `${p.label}: ${formatTokenCount(p.tokens)} tokens`),
    note:
      `Last request: ${formatTokenCount(parts.total)} tokens. ` +
      "The system prompt and tool definitions are estimated from their size; the conversation is the rest.",
  };
}
