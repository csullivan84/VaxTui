import { watch, type Ref } from "vue";
import { announceA11y } from "../../services/a11yAnnouncer";

// Speaks each distinct error once. Polled views (running work, every 3 s)
// set the same error again and again; a role=alert would repeat it, or speak
// it each time its element is shown again.
export function announceErrorOnce(error: Ref<string>, what: string) {
  const spoken = new Set<string>();
  watch(error, (text) => {
    if (!text || spoken.has(text)) return;
    spoken.add(text);
    announceA11y(`${what}: ${text}`, "assertive");
  });
}
