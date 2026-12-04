// Monaco's own "auto" cannot detect a screen reader in a browser (it stays
// unknown), so its screen-reader mode follows VaxTui's screen reader mode.
import { watch } from "vue";
import { useScreenReaderMode } from "./screenReaderMode";

type Accessibility = "on" | "auto";

export function monacoAccessibilitySupport(): Accessibility {
  return useScreenReaderMode().screenReaderMode.value ? "on" : "auto";
}

/** Keep a live editor (or diff editor) following screen reader mode, so the
 *  palette toggle applies without reopening it. Returns the stop handle. */
export function followScreenReaderMode(editor: {
  updateOptions(options: { accessibilitySupport: Accessibility }): void;
}): () => void {
  return watch(useScreenReaderMode().screenReaderMode, () =>
    editor.updateOptions({ accessibilitySupport: monacoAccessibilitySupport() }),
  );
}
