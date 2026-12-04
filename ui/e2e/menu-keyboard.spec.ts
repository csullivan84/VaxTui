import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import {
  captureAnnouncements,
  createConversationViaAPIWithDetails,
  testWorkingDirectory,
} from "./helpers";

// Global shortcuts work while typing, but stay out of dialogs, IME composition,
// keys a local handler took, and the shell. Ctrl+` moves between the chat's
// composer and the selected Workbench terminal.
test.use({ viewport: { width: 1280, height: 900 }, isMobile: false, hasTouch: false });

async function macPlatform(page: Page) {
  await page.addInitScript(() => {
    Object.defineProperty(Navigator.prototype, "platform", { get: () => "MacIntel" });
  });
}

function fixtureDirectory() {
  return mkdtempSync(join(testWorkingDirectory(), "menu-keyboard-"));
}

async function closeTerminalsIn(request: APIRequestContext, cwd: string) {
  const terminals: Array<{ id: string; cwd: string }> = await (
    await request.get("/api/terminals")
  ).json();
  for (const t of terminals.filter((t) => t.cwd === cwd)) {
    await request.delete(`/api/terminals/${encodeURIComponent(t.id)}`);
  }
}

const chatTab = (page: Page) => page.getByRole("tab", { name: "Chat", exact: true });
const workbenchTab = (page: Page) => page.getByRole("tab", { name: "Workbench", exact: true });
const terminalInput = (page: Page) =>
  page.getByRole("textbox", { name: "Terminal input", exact: true });

test.describe("keyboard shortcuts", () => {
  test("dialogs keep background actions and the terminal toggle out", async ({ page, request }) => {
    const cwd = fixtureDirectory();
    try {
      const { conversationId } = await createConversationViaAPIWithDetails(request, "Hello", {
        cwd,
      });
      await page.goto(`/c/${conversationId}`);
      const input = page.getByTestId("message-input");
      await input.press("ControlOrMeta+p");
      const dialog = page.getByRole("dialog");
      const finder = dialog.getByRole("textbox").first();
      await expect(finder).toBeFocused();
      const url = page.url();
      for (const key of [
        "ControlOrMeta+Shift+D",
        "ControlOrMeta+Shift+X",
        "Control+Backquote",
        "Alt+ArrowDown",
      ]) {
        await finder.press(key);
        await expect(dialog).toBeVisible();
        await expect(page.locator(".diff-viewer-overlay")).toHaveCount(0);
        await expect(page.locator(".terminal-panel-tab")).toHaveCount(0);
        await expect(chatTab(page)).toHaveAttribute("aria-selected", "true");
      }
      await finder.press("Control+m");
      await finder.press("n");
      await expect(finder).toHaveValue("n");
      await expect(page).toHaveURL(url);
      await page.keyboard.press("Escape");
      await expect(dialog).toBeHidden();

      await input.press("ControlOrMeta+k");
      const palette = page.locator(".command-palette-input");
      await expect(palette).toBeFocused();
      await palette.press("ControlOrMeta+Shift+D");
      await palette.press("Control+Backquote");
      await expect(page.locator(".diff-viewer-overlay")).toHaveCount(0);
      await expect(page.locator(".terminal-panel-tab")).toHaveCount(0);
      await palette.press("ControlOrMeta+k");
      await expect(palette).toBeHidden();

      await input.press("ControlOrMeta+Shift+D");
      await expect(page.locator(".diff-viewer-overlay")).toBeVisible();
      // This overlay need not move focus, so checking only event.target is insufficient.
      await input.focus();
      await input.press("Control+Backquote");
      await input.press("ControlOrMeta+Shift+X");
      await expect(page.locator(".terminal-panel-tab")).toHaveCount(0);
      await expect(page).toHaveURL(url);
    } finally {
      await closeTerminalsIn(request, cwd);
      rmSync(cwd, { recursive: true, force: true });
    }
  });

  test("already handled and composing keys do not trigger either handler", async ({ page }) => {
    await page.goto("/new");
    const input = page.getByTestId("message-input");
    await expect(input).toBeVisible();
    for (const state of ["handled", "composing", "safari-composing"]) {
      await input.evaluate((element, state) => {
        // Command on a Mac, Control elsewhere; the chord and the terminal use Control.
        const mac = navigator.platform.toUpperCase().includes("MAC");
        for (const [key, code, shiftKey, mod] of [
          ["D", "KeyD", true, true],
          ["k", "KeyK", false, true],
          ["p", "KeyP", false, true],
          ["m", "KeyM", false, false],
          ["`", "Backquote", false, false],
        ] as const) {
          const event = new KeyboardEvent("keydown", {
            key,
            code,
            shiftKey,
            ctrlKey: !(mod && mac),
            metaKey: mod && mac,
            bubbles: true,
            cancelable: true,
            isComposing: state === "composing",
            keyCode: state === "safari-composing" ? 229 : 0,
          });
          if (state === "handled") event.preventDefault();
          element.dispatchEvent(event);
        }
      }, state);
      await expect(page.locator(".diff-viewer-overlay, .command-palette-overlay")).toHaveCount(0);
      await expect(page.getByRole("dialog")).toHaveCount(0);
      await expect(page.locator(".terminal-panel-tab")).toHaveCount(0);
    }
    await input.press("n");
    await expect(input).toHaveValue("n");
    await input.press("ControlOrMeta+k");
    await expect(page.locator(".command-palette-input")).toBeVisible();
  });

  test("text fields respect local key handlers; Ctrl+` toggles chat and terminal", async ({
    page,
    request,
  }) => {
    const cwd = fixtureDirectory();
    try {
      const { conversationId } = await createConversationViaAPIWithDetails(request, "Hello", {
        cwd,
      });
      await page.goto(`/c/${conversationId}`);
      const input = page.getByTestId("message-input");
      await input.fill("keep this draft");
      await page.evaluate(() => {
        for (const tag of ["input", "div"]) {
          const field = document.createElement(tag);
          if (tag === "div") field.contentEditable = "true";
          field.id = `terminal-shortcut-${tag}`;
          field.style.cssText = "position:fixed;top:0;left:0;width:100px;height:30px;z-index:9999";
          document.body.append(field);
        }
      });
      for (const selector of [
        '[data-testid="message-input"]',
        "#terminal-shortcut-input",
        "#terminal-shortcut-div",
      ]) {
        const field = page.locator(selector);
        await field.press("ControlOrMeta+Shift+D");
        await expect(page.locator(".diff-viewer-overlay")).toBeVisible();
        await page.keyboard.press("Escape");
        await expect(page.locator(".diff-viewer-overlay")).toHaveCount(0);
        await field.evaluate((element) => {
          (element as HTMLElement).onkeydown = (event) => {
            if (event.code === "Backquote") event.preventDefault();
          };
        });
        const tabs = await page.locator(".terminal-panel-tab").count();
        await field.press("Control+Backquote");
        await expect(field).toBeFocused();
        await expect(chatTab(page)).toHaveAttribute("aria-selected", "true");
        await expect(page.locator(".terminal-panel-tab")).toHaveCount(tabs);
        await field.evaluate((element) => {
          (element as HTMLElement).onkeydown = null;
        });
        await field.press("Control+Backquote");
        await expect(terminalInput(page)).toBeFocused();
        await expect(workbenchTab(page)).toHaveAttribute("aria-selected", "true");
        // The first press opens a shell; later ones return to it.
        await expect(page.locator(".terminal-panel-tab")).toHaveCount(1);
        await terminalInput(page).press("Control+Backquote");
        await expect(chatTab(page)).toHaveAttribute("aria-selected", "true");
        await expect(input).toBeFocused();
      }
      await expect(input).toHaveValue("keep this draft");
      await page.getByRole("button", { name: "More options", exact: true }).click();
      await expect(page.locator(".chat-overflow-popover")).toBeVisible();
      await page.keyboard.press("ControlOrMeta+Shift+D");
      await expect(page.locator(".diff-viewer-overlay")).toBeVisible();
    } finally {
      await closeTerminalsIn(request, cwd);
      rmSync(cwd, { recursive: true, force: true });
    }
  });

  test("Ctrl+` returns to the selected terminal and ignores held-key repeats", async ({
    page,
    request,
  }) => {
    const cwd = fixtureDirectory();
    try {
      const { conversationId } = await createConversationViaAPIWithDetails(request, "Hello", {
        cwd,
      });
      await page.goto(`/c/${conversationId}`);
      const input = page.getByTestId("message-input");
      await expect(input).toBeEnabled();
      await input.press("Control+Backquote");
      await expect(terminalInput(page)).toBeFocused();
      await expect(page.locator(".terminal-panel-tab-running")).toHaveCount(1);
      const selectedView = page.locator("[data-terminal-id]:visible");
      const firstId = await selectedView.getAttribute("data-terminal-id");
      // A second shell, opened from the composer.
      await terminalInput(page).press("Control+Backquote");
      await expect(input).toBeFocused();
      await input.fill("!");
      await page.getByTestId("send-button").click();
      await expect(page.locator(".terminal-panel-tab-running")).toHaveCount(2);
      await expect(selectedView).not.toHaveAttribute("data-terminal-id", firstId!);
      await page.locator(".terminal-panel-tab").first().click();
      await expect(selectedView).toHaveAttribute("data-terminal-id", firstId!);

      await chatTab(page).click();
      await input.focus();
      await page.keyboard.down("Control");
      await page.keyboard.down("Backquote");
      await expect(terminalInput(page)).toBeFocused();
      await expect(selectedView).toHaveAttribute("data-terminal-id", firstId!);
      // A held key's repeat neither leaves the terminal nor opens another.
      await page.keyboard.down("Backquote");
      await expect(workbenchTab(page)).toHaveAttribute("aria-selected", "true");
      await expect(terminalInput(page)).toBeFocused();
      await page.keyboard.up("Backquote");
      await page.keyboard.up("Control");
      await terminalInput(page).press("Control+Backquote");
      await expect(input).toBeFocused();
      await input.press("Control+Backquote");
      await expect(terminalInput(page)).toBeFocused();
      await expect(selectedView).toHaveAttribute("data-terminal-id", firstId!);
      await expect(page.locator(".terminal-panel-tab-running")).toHaveCount(2);
    } finally {
      await closeTerminalsIn(request, cwd);
      rmSync(cwd, { recursive: true, force: true });
    }
  });

  test("the shell keeps Control keys; its output log keeps the app's shortcuts", async ({
    page,
    request,
  }) => {
    const cwd = fixtureDirectory();
    try {
      // Keep the fixture alive until explicit cleanup.
      writeFileSync(
        join(cwd, "keys.sh"),
        "stty raw -echo\nprintf ready > ready\nIFS= read -r -d q keys\nstty sane\nprintf '%s' \"$keys\" | od -An -tx1 > received\nread -r\n",
      );
      const { conversationId } = await createConversationViaAPIWithDetails(request, "Hello", {
        cwd,
      });
      await page.goto(`/c/${conversationId}`);
      const input = page.getByTestId("message-input");
      await input.fill("!bash keys.sh");
      await page.getByTestId("send-button").click();
      await expect.poll(() => existsSync(join(cwd, "ready"))).toBe(true);
      await expect(terminalInput(page)).toBeFocused();
      for (const key of ["Control+k", "Control+b"]) {
        await terminalInput(page).press(key);
        await expect(page.locator(".command-palette-overlay, .diff-viewer-overlay")).toHaveCount(0);
      }
      await terminalInput(page).press("Control+Backquote");
      await expect(input).toBeFocused();
      await input.press("Control+Backquote");
      await expect(terminalInput(page)).toBeFocused();

      // Tab moves to the read-only output log, where VoiceOver reads. Ctrl+`
      // still goes back to the chat from there, and app shortcuts work there.
      const log = page.getByRole("log", { name: /terminal output/i });
      await terminalInput(page).press("Tab");
      await expect(log).toBeFocused();
      await log.press("Control+Backquote");
      await expect(chatTab(page)).toHaveAttribute("aria-selected", "true");
      await expect(input).toBeFocused();
      await input.press("Control+Backquote");
      await terminalInput(page).press("Tab");
      await expect(log).toBeFocused();
      // The diff viewer lives with the chat, which comes forward to show it.
      await log.press("ControlOrMeta+Shift+D");
      await expect(page.locator(".diff-viewer-overlay")).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(page.locator(".diff-viewer-overlay")).toHaveCount(0);

      await input.press("Control+Backquote");
      await expect(terminalInput(page)).toBeFocused();
      await terminalInput(page).press("q");
      await expect
        .poll(() =>
          existsSync(join(cwd, "received"))
            ? readFileSync(join(cwd, "received"), "utf8").trim().replace(/\s+/g, " ")
            : null,
        )
        .toBe("0b 02");
    } finally {
      await closeTerminalsIn(request, cwd);
      rmSync(cwd, { recursive: true, force: true });
    }
  });

  test("Mac Command shortcuts still reach Shelley from the terminal", async ({ page, request }) => {
    await macPlatform(page);
    const cwd = fixtureDirectory();
    try {
      const { conversationId } = await createConversationViaAPIWithDetails(request, "Hello", {
        cwd,
      });
      await page.goto(`/c/${conversationId}`);
      const input = page.getByTestId("message-input");
      await expect(input).toBeEnabled();
      await input.press("Control+Backquote");
      await expect(terminalInput(page)).toBeFocused();
      await terminalInput(page).press("Meta+k");
      const palette = page.locator(".command-palette-input");
      await expect(palette).toBeFocused();
      await palette.press("Meta+k");
      await expect(palette).toHaveCount(0);
      await terminalInput(page).press("Meta+Shift+D");
      await expect(page.locator(".diff-viewer-overlay")).toBeVisible();
    } finally {
      await closeTerminalsIn(request, cwd);
      rmSync(cwd, { recursive: true, force: true });
    }
  });

  test("archiving from the composer says so", async ({ page, request }) => {
    const spoken = await captureAnnouncements(page);
    const { conversationId } = await createConversationViaAPIWithDetails(request, "Hello");
    await page.goto(`/c/${conversationId}`);
    const input = page.getByTestId("message-input");
    await input.fill("half a thought");
    await input.press("ControlOrMeta+Shift+X");
    await expect.poll(spoken).toContain("Conversation archived.");
    await expect
      .poll(
        async () =>
          (await (await request.get(`/api/conversation/${conversationId}`)).json()).conversation
            ?.archived,
      )
      .toBe(true);
  });
});
