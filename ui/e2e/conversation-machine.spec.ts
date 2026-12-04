import { test, expect, type Page } from "@playwright/test";
import { captureAnnouncements, createConversationViaAPI } from "./helpers";

// Moving a conversation to another machine (P09): the dialog opens from the
// overflow menu and the command palette, starts on its radio group, shows the
// server's refusal as an alert, and on a move says where the conversation now
// works and returns focus to the composer. The test server reaches no SSH
// host, so the successful move's response is the server's shape, fulfilled
// here; the refusal is the real server's.

async function openFromOverflowMenu(page: Page) {
  await page.getByRole("button", { name: "More options" }).click();
  await page.getByRole("button", { name: /^Move to another machine/ }).click();
}

test.describe("Move to another machine", () => {
  test("refusal is an alert; a move is spoken and focus returns to the composer", async ({
    page,
    request,
  }) => {
    const spoken = await captureAnnouncements(page);
    const slug = await createConversationViaAPI(request, "Hello");
    await page.goto(`/c/${slug}`);

    await openFromOverflowMenu(page);
    const dialog = page.getByRole("dialog", { name: "Move to another machine" });
    await expect(dialog).toBeVisible();
    const here = dialog.getByRole("radio", { name: "This host" });
    await expect(here).toBeFocused();
    await expect(here).toBeChecked();
    await expect(
      dialog.getByRole("group", { name: "Where this conversation works" }),
    ).toBeVisible();

    await dialog.getByRole("radio", { name: "An SSH host" }).check();
    await dialog.getByRole("textbox", { name: "SSH host" }).fill("-oProxyCommand=touch /tmp/x");
    await dialog.getByRole("textbox", { name: "Directory there" }).fill("/tmp");
    await dialog.getByRole("button", { name: "Move", exact: true }).click();
    await expect(dialog.getByRole("alert")).toContainText("is not an SSH host");
    await expect(dialog).toBeVisible();

    await page.route("**/api/conversation/*/machine", async (route) => {
      const body = route.request().postDataJSON() as { host: string; dir: string };
      expect(body).toEqual({ host: "build-box", dir: "/home/dev/project" });
      await route.fulfill({
        json: { conversation: { cwd: "/home/dev/project" }, ssh_host: "build-box" },
      });
    });
    await dialog.getByRole("textbox", { name: "SSH host" }).fill("build-box");
    await dialog.getByRole("textbox", { name: "Directory there" }).fill("/home/dev/project");
    await dialog.getByRole("button", { name: "Move", exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect.poll(spoken).toContain("Now working on build-box in /home/dev/project.");
    await expect(page.locator("#shelley-message-input")).toBeFocused();
  });

  test("the command palette opens it", async ({ page, request }) => {
    const slug = await createConversationViaAPI(request, "Hello");
    await page.goto(`/c/${slug}`);
    await page.getByRole("button", { name: "More options" }).click();
    await page.locator(".overflow-menu-item", { hasText: /Command menu/ }).click();
    const input = page.locator(".command-palette-input");
    await expect(input).toBeFocused();
    await input.fill("move to another machine");
    await expect(page.locator(".command-palette-item.selected")).toContainText(
      "Move to another machine",
    );
    await input.press("Enter");
    const dialog = page.getByRole("dialog", { name: "Move to another machine" });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole("radio", { name: "This host" })).toBeFocused();
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect(page.locator("#shelley-message-input")).toBeFocused();
  });
});
