import type { Directive } from "vue";

// v-aria-disabled="cond": the control is unavailable while cond holds, but it
// stays focusable. `disabled` on the focused control (a button that starts a
// save, a checkbox that starts a bulk change, the input a form submits from)
// drops keyboard and VoiceOver focus to the page body. Here the control says
// aria-disabled="true", a text field turns read-only, and activation is
// swallowed before the control's own handlers run: a click (which Enter and
// Space on a button, and a form's implicit submit, also fire) and Enter in a
// text field.
const unavailable = new WeakSet<HTMLElement>();

function swallow(event: Event) {
  if (!unavailable.has(event.currentTarget as HTMLElement)) return;
  if (event.type === "keydown" && (event as KeyboardEvent).key !== "Enter") return;
  event.preventDefault();
  event.stopImmediatePropagation();
}

function textField(el: HTMLElement): el is HTMLInputElement | HTMLTextAreaElement {
  if (el.tagName === "TEXTAREA") return true;
  const type = (el as HTMLInputElement).type;
  return el.tagName === "INPUT" && type !== "checkbox" && type !== "radio";
}

function apply(el: HTMLElement, on: boolean) {
  if (on) {
    unavailable.add(el);
    el.setAttribute("aria-disabled", "true");
  } else {
    unavailable.delete(el);
    el.removeAttribute("aria-disabled");
  }
  if (textField(el)) el.readOnly = on;
}

export const vAriaDisabled: Directive<HTMLElement, boolean | null | undefined> = {
  mounted(el, { value }) {
    // Marks the control as the directive's, so the shared dimmed look in
    // styles.css leaves hand-rolled aria-disabled controls alone.
    el.setAttribute("data-aria-disabled-directive", "");
    // Capture on the element itself: at the target, capture listeners run
    // before the element's ordinary click listeners (Vue's @click).
    el.addEventListener("click", swallow, true);
    if (textField(el)) el.addEventListener("keydown", swallow, true);
    apply(el, !!value);
  },
  updated(el, { value }) {
    apply(el, !!value);
  },
  beforeUnmount(el) {
    el.removeEventListener("click", swallow, true);
    el.removeEventListener("keydown", swallow, true);
    unavailable.delete(el);
  },
};
