// Stack-aware Escape handling for stacked modals.
//
// PrimeVue's Dialog binds its own document-level Escape listener per instance
// with no awareness of stacking, so when modals are layered (e.g. the add/edit
// dialog on top of the Manage Models list) a single Escape closes ALL of them.
// We disable PrimeVue's built-in close-on-escape (see Modal.vue) and route
// Escape through this shared stack instead, so only the topmost open modal
// closes. Each open Modal registers its close callback; one document listener
// (installed lazily) invokes just the last-registered one.

import { isImeComposing } from "../../utils/imeComposing";

export interface ModalEscapeOptions {
  /** Return false to leave this Escape event untouched (e.g. an inner widget owns it). */
  shouldHandle?: (event: KeyboardEvent) => boolean;
  /** Optional dialog root; used to avoid stealing focus when close moves focus elsewhere. */
  container?: () => HTMLElement | null;
}

interface ModalEntry {
  close: () => void;
  restoreFocusTo: HTMLElement | null;
  shouldHandle?: (event: KeyboardEvent) => boolean;
  container?: () => HTMLElement | null;
}

const stack: ModalEntry[] = [];

function onKeydown(event: KeyboardEvent) {
  if (
    event.key !== "Escape" ||
    event.defaultPrevented ||
    isImeComposing(event) ||
    stack.length === 0
  ) {
    return;
  }
  const top = stack[stack.length - 1];
  if (top.shouldHandle && !top.shouldHandle(event)) return;
  event.preventDefault();
  event.stopPropagation();
  // Close only the topmost modal.
  top.close();
}

let listening = false;

export function pushModalEscape(close: () => void, options?: ModalEscapeOptions): void {
  if (!listening) {
    document.addEventListener("keydown", onKeydown);
    listening = true;
  }
  const existing = stack.findIndex((entry) => entry.close === close);
  if (existing !== -1) stack.splice(existing, 1);
  const active = document.activeElement;
  stack.push({
    close,
    restoreFocusTo: active instanceof HTMLElement ? active : null,
    shouldHandle: options?.shouldHandle,
    container: options?.container,
  });
}

export function popModalEscape(close: () => void): void {
  let i = -1;
  for (let candidate = stack.length - 1; candidate >= 0; candidate--) {
    if (stack[candidate].close === close) {
      i = candidate;
      break;
    }
  }
  if (i === -1) return;
  const [entry] = stack.splice(i, 1);
  if (i !== stack.length || !entry.restoreFocusTo?.isConnected) return;
  const closedContainer = entry.container?.() ?? null;
  window.requestAnimationFrame(() => {
    if (!entry.restoreFocusTo?.isConnected) return;
    const active = document.activeElement;
    const focusNeedsRestore =
      !active ||
      active === document.body ||
      active === document.documentElement ||
      (closedContainer !== null && closedContainer.contains(active));
    if (focusNeedsRestore) entry.restoreFocusTo.focus();
  });
}

export function isTopModal(close: () => void): boolean {
  return stack.length > 0 && stack[stack.length - 1].close === close;
}

const FOCUSABLE_SELECTOR = [
  "a[href]",
  "area[href]",
  "button:not([disabled])",
  'input:not([disabled]):not([type="hidden"])',
  "select:not([disabled])",
  "textarea:not([disabled])",
  "iframe",
  "audio[controls]",
  "video[controls]",
  '[contenteditable]:not([contenteditable="false"])',
  '[tabindex]:not([tabindex="-1"])',
].join(", ");

function isElementVisible(el: HTMLElement, root: HTMLElement): boolean {
  let current: HTMLElement | null = el;
  while (current && current !== root) {
    if (current.hidden) return false;
    const style = window.getComputedStyle(current);
    if (style.display === "none" || style.visibility === "hidden") return false;
    current = current.parentElement;
  }
  return true;
}

export function getFocusableElements(container: HTMLElement): HTMLElement[] {
  return Array.from(container.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter((el) => {
    if (el.hasAttribute("inert") || el.closest("[inert]")) return false;
    if (el.getAttribute("aria-hidden") === "true" || el.closest('[aria-hidden="true"]')) {
      return false;
    }
    return isElementVisible(el, container);
  });
}

/** Cycle Tab/Shift+Tab within a modal dialog container. */
export function trapFocusOnTab(container: HTMLElement | null, event: KeyboardEvent): void {
  if (event.key !== "Tab" || !container) return;
  const focusables = getFocusableElements(container);
  if (focusables.length === 0) {
    event.preventDefault();
    container.focus();
    return;
  }
  const first = focusables[0];
  const last = focusables[focusables.length - 1];
  const active = document.activeElement;
  if (event.shiftKey) {
    if (!active || !container.contains(active) || active === first) {
      event.preventDefault();
      last.focus();
    }
  } else {
    if (!active || !container.contains(active) || active === last) {
      event.preventDefault();
      first.focus();
    }
  }
}
