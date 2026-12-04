import { watch, type Ref } from "vue";
import { announceA11y } from "../../services/a11yAnnouncer";

// Speaks an error once while it lasts. Polled views (running work, every 3 s)
// set the same error again and again; a role=alert would repeat it, or speak
// it each time its element is shown again. The polls clear the error only
// when a request succeeds, so a cleared error is a recovery, and the same
// failure after it is news again.
export function announceErrorOnce(error: Ref<string>, what: string) {
  let spoken = "";
  watch(error, (text) => {
    if (text === spoken) return;
    spoken = text;
    if (text) announceA11y(`${what}: ${text}`, "assertive");
  });
}
