import { ref, useId } from "vue";
import type Popover from "primevue/popover";

// A notice's Details popover, for keyboard and screen reader use: the trigger
// reports aria-expanded and names the panel it controls, the panel takes
// focus when it opens (autofocus on its close button, which Popover honours),
// and Escape (through Popover) or the close button give focus back to Details.
export function useNoticePanel() {
  const panel = ref<InstanceType<typeof Popover>>();
  const trigger = ref<HTMLButtonElement>();
  const open = ref(false);
  const panelId = useId();
  return {
    panel,
    trigger,
    open,
    panelId,
    onShow: () => (open.value = true),
    onHide: () => (open.value = false),
    close() {
      panel.value?.hide();
      trigger.value?.focus();
    },
    /** Whether focus is in the notice or in its panel, which Popover moves to body. */
    holdsFocus(root: HTMLElement | undefined): boolean {
      const active = document.activeElement;
      if (!active) return false;
      return !!root?.contains(active) || !!document.getElementById(panelId)?.contains(active);
    },
  };
}
