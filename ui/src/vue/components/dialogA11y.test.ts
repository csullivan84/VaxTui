import assert from "node:assert/strict";
import { mountVueComponent } from "../../../scripts/vue-component-test";
import { A11Y_ANNOUNCE_EVENT, type A11yAnnouncementDetail } from "../../services/a11yAnnouncer";

async function run(name: string, test: () => Promise<void>) {
  try {
    await test();
    console.log(`✓ ${name}`);
  } catch (error) {
    console.error(`✗ ${name}`);
    throw error;
  }
}

const MODAL_STUB = `
  import { h } from "vue";
  export default {
    props: ["isOpen", "title", "className"],
    emits: ["close"],
    render() {
      if (!this.isOpen) return null;
      return h("div", { role: "dialog", "aria-modal": "true", "aria-label": this.title }, [
        this.$slots["title-right"]?.(),
        this.$slots.default?.(),
        this.$slots.footer?.(),
      ]);
    },
  };
`;

const BUTTON_STUB = `
  import { h } from "vue";
  export default {
    props: ["label", "disabled"],
    render() {
      return h("button", { type: "button", disabled: this.disabled, ...this.$attrs }, this.$slots.default?.() ?? this.label);
    },
  };
`;

await run("CommandPalette is a modal dialog, closes on Escape off-input, surfaces errors without alert(), and omits vm-integrations", async () => {
  const announcements: A11yAnnouncementDetail[] = [];
  const onAnnounce = (ev: Event) => announcements.push((ev as CustomEvent<A11yAnnouncementDetail>).detail);
  const originalScrollIntoView = globalThis.HTMLElement?.prototype.scrollIntoView;
  let closedCount = 0;

  const view = await mountVueComponent(
    "src/vue/components/CommandPalette.vue",
    {
      isOpen: true,
      conversations: [],
      currentConversation: {
        conversation_id: "c1",
        slug: "test-conv",
        cwd: "/repo",
        git_repo_root: "/repo",
        archived: false,
      },
      cwd: "/repo",
      hasCwd: true,
      canRecordAudio: false,
      canRecordScreen: false,
      onClose: () => {
        closedCount++;
      },
    },
    {
      moduleStubs: {
        "../../services/api": `
          export const api = {
            listDirectory: () => Promise.resolve({}),
            searchConversationsFTS: () => Promise.resolve([]),
            createGitWorktree: () => Promise.reject(new Error("branch already exists")),
          };
        `,
        "../../services/messageStore": `
          export const messageStore = {
            wipeAndRotateKey: () => Promise.reject(new Error("network offline")),
          };
        `,
      },
    },
  );
  view.window.HTMLElement.prototype.scrollIntoView = () => {};
  view.window.addEventListener(A11Y_ANNOUNCE_EVENT, onAnnounce);
  (view.window as unknown as { __SHELLEY_INIT__?: Record<string, unknown> }).__SHELLEY_INIT__ = {
    is_exe_dev: true,
  };
  let alertCalled = false;
  view.window.alert = () => {
    alertCalled = true;
  };
  try {
    await view.flush();
    const dialog = view.container.querySelector<HTMLElement>(".command-palette");
    assert.equal(dialog?.getAttribute("role"), "dialog", "CommandPalette has role=dialog");
    assert.equal(dialog?.getAttribute("aria-modal"), "true", "CommandPalette is aria-modal");
    assert.equal(dialog?.getAttribute("aria-label"), "Command palette", "CommandPalette has label");
    assert.equal(
      view.container.textContent?.includes("VM integrations"),
      false,
      "vm-integrations cut from CommandPalette even when is_exe_dev is true",
    );

    // Trigger clear-local-cache error -> inline alert + assertive announcement, no window.alert.
    const items = Array.from(view.container.querySelectorAll<HTMLElement>('[role="option"]'));
    const clearCacheItem = items.find((el) => el.textContent?.includes("Clear local cache"));
    assert.ok(clearCacheItem, "Clear local cache option renders");
    clearCacheItem.click();
    await view.flush();
    await view.flush();
    assert.equal(alertCalled, false, "never calls window.alert()");
    const alertEl = view.container.querySelector('[role="alert"]');
    assert.ok(alertEl?.textContent?.includes("Failed to clear local cache"), "inline error alert renders");
    assert.ok(
      announcements.some(
        (a) => a.politeness === "assertive" && a.text.includes("Failed to clear local cache"),
      ),
      "assertive announcement fired for cache error",
    );

    // Trigger worktree error -> inline alert + assertive announcement.
    const worktreeItem = items.find((el) => el.textContent?.includes("New Conversation in New Worktree"));
    assert.ok(worktreeItem, "New worktree option renders");
    worktreeItem.click();
    await view.flush();
    await view.flush();
    const wtAlert = view.container.querySelector('[role="alert"]');
    assert.ok(wtAlert?.textContent?.includes("branch already exists"), "worktree error surfaces in UI");
    assert.ok(
      announcements.some(
        (a) => a.politeness === "assertive" && a.text.includes("branch already exists"),
      ),
      "assertive announcement fired for worktree error",
    );

    // Move focus off input onto dismiss button; Escape still closes CommandPalette.
    const dismissBtn = view.container.querySelector<HTMLButtonElement>(".command-palette-error-dismiss");
    assert.ok(dismissBtn, "dismiss button exists");
    dismissBtn.focus();
    view.document.dispatchEvent(
      new view.window.KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }),
    );
    assert.equal(closedCount, 1, "Escape closes CommandPalette even when focus is off input");
  } finally {
    view.window.removeEventListener(A11Y_ANNOUNCE_EVENT, onAnnounce);
    if (originalScrollIntoView) view.window.HTMLElement.prototype.scrollIntoView = originalScrollIntoView;
    view.close();
  }
});

await run("FileFinderModal exposes combobox/listbox semantics, live region, and alert error", async () => {
  const view = await mountVueComponent(
    "src/vue/components/FileFinderModal.vue",
    { isOpen: true, initialDir: "/repo" },
    {
      childStubs: {
        "Modal.vue": MODAL_STUB,
        "DirectoryPickerModal.vue": "export default { render() { return null; } };",
        "HighlightedText.vue": "export default { props: ['text'], template: '<span>{{ text }}</span>' };",
      },
      moduleStubs: {
        "../../services/api": `
          export const api = {
            findFiles(_dir, q, _signal, opts) {
              if (globalThis.__ffReject) return Promise.reject(new Error("permission denied"));
              if (opts?.content === "only") return new Promise((resolve) => { globalThis.__ffResolveGrep = resolve; });
              return Promise.resolve({
                dir: "/repo",
                search_dir: "/repo",
                match_query: q,
                matches: [
                  { path: "src/app.ts" },
                  { path: "src/main.ts" },
                ],
                truncated: false,
              });
            },
          };
        `,
      },
    },
  );
  view.window.HTMLElement.prototype.scrollIntoView = () => {};
  try {
    for (let i = 0; i < 4; i++) await view.flush();
    const input = view.container.querySelector<HTMLInputElement>("input.grp-filter");
    const listbox = view.container.querySelector<HTMLElement>(".grp-list");
    const options = view.container.querySelectorAll<HTMLElement>('[role="option"]');
    assert.equal(input?.getAttribute("role"), "combobox", "filter input has role=combobox");
    assert.equal(input?.getAttribute("aria-expanded"), "true", "combobox reports aria-expanded");
    assert.equal(input?.getAttribute("aria-controls"), listbox?.id, "aria-controls matches listbox id");
    assert.equal(listbox?.getAttribute("role"), "listbox", "list has role=listbox");
    assert.equal(options.length, 2, "renders two file options");
    assert.equal(input?.getAttribute("aria-activedescendant"), options[0].id, "points to first option");
    assert.equal(options[0].getAttribute("aria-selected"), "true", "first option is selected");

    // ArrowDown updates active option and polite live region.
    input?.dispatchEvent(new view.window.KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
    await view.flush();
    assert.equal(input?.getAttribute("aria-activedescendant"), options[1].id, "ArrowDown updates activedescendant");
    const status = view.container.querySelector('[role="status"][aria-live="polite"]');
    assert.ok(status?.textContent?.includes("2 files"), "live region announces result count");
    assert.ok(status?.textContent?.includes("src/main.ts"), "live region announces highlighted file");

    // Trigger error -> .grp-error has role="alert".
    (globalThis as Record<string, unknown>).__ffReject = true;
    view.props.isOpen = false;
    await view.flush();
    view.props.isOpen = true;
    for (let i = 0; i < 4; i++) await view.flush();
    const errEl = view.container.querySelector(".grp-error");
    assert.equal(errEl?.getAttribute("role"), "alert", "error element exposes role=alert");
    assert.ok(errEl?.textContent?.includes("permission denied"), "error text is rendered");
  } finally {
    delete (globalThis as Record<string, unknown>).__ffReject;
    delete (globalThis as Record<string, unknown>).__ffResolveGrep;
    view.close();
  }
});

await run("ExportPage replaces window.confirm with Modal and keeps checkbox synced on cancel", async () => {
  const view = await mountVueComponent(
    "src/vue/components/ExportPage.vue",
    { conversationId: "conv-1" },
    {
      childStubs: {
        "Modal.vue": MODAL_STUB,
        "MarkdownContent.vue": "export default { props: ['text'], template: '<div>{{ text }}</div>' };",
      },
      moduleStubs: {
        "primevue/button": BUTTON_STUB,
        "../../services/api": `
          export const api = {
            getConversationWithProgress: () => Promise.resolve({
              conversation: { conversation_id: "conv-1", slug: "demo" },
              messages: [],
            }),
          };
        `,
        "../../utils/conversationMarkdown": `
          export function conversationToMarkdown(_conv, _msgs, opts) {
            return opts.includeToolOutputs ? "with-tools" : "without-tools";
          }
        `,
      },
    },
  );
  let confirmCalled = false;
  view.window.confirm = () => {
    confirmCalled = true;
    return false;
  };
  try {
    for (let i = 0; i < 4; i++) await view.flush();
    const textarea = view.container.querySelector<HTMLTextAreaElement>("textarea.export-src");
    assert.ok(textarea, "markdown editor renders");
    textarea.value = "custom hand edit";
    textarea.dispatchEvent(new view.window.Event("input", { bubbles: true }));
    await view.flush();

    const checkbox = view.container.querySelector<HTMLInputElement>('input[type="checkbox"]');
    assert.equal(checkbox?.checked, true, "starts checked");
    checkbox!.checked = false;
    checkbox!.dispatchEvent(new view.window.Event("change", { bubbles: true }));
    await view.flush();

    assert.equal(confirmCalled, false, "never calls window.confirm()");
    assert.equal(checkbox?.checked, true, "checkbox stays synced while confirmation is pending");
    const dialog = view.container.querySelector('[role="dialog"][aria-label="Discard edits?"]');
    assert.ok(dialog, "confirmation Modal opens");

    // Cancel keeps edits and checkbox checked.
    const cancelBtn = Array.from(dialog.querySelectorAll("button")).find((b) =>
      b.textContent?.includes("Cancel"),
    );
    cancelBtn?.click();
    await view.flush();
    assert.equal(view.container.querySelector('[role="dialog"]'), null, "Modal closes on cancel");
    assert.equal(checkbox?.checked, true, "checkbox remains checked after cancel");
    assert.equal(textarea.value, "custom hand edit", "hand edits preserved on cancel");
  } finally {
    view.close();
  }
});

await run("NotificationsModal labels toggles/delete button and removes exe.dev push section", async () => {
  const view = await mountVueComponent(
    "src/vue/components/NotificationsModal.vue",
    { isOpen: true },
    {
      childStubs: {
        "Modal.vue": MODAL_STUB,
        "ConfigFieldInput.vue": "export default { render() { return null; } };",
      },
      moduleStubs: {
        "primevue/button": BUTTON_STUB,
        "primevue/inputtext": "export default { render() { return null; } };",
        "../../services/api": `
          export const notificationChannelsApi = {
            getChannels: () => Promise.resolve([
              { channel_id: "ch1", channel_type: "webhook", display_name: "Ops Webhook", enabled: true, config: {}, configured_secrets: [] },
            ]),
          };
        `,
        "../../services/notifications": `
          export const getBrowserNotificationState = () => "granted";
          export const requestBrowserNotificationPermission = () => Promise.resolve(true);
          export const isChannelEnabled = () => true;
          export const setChannelEnabled = () => {};
          export const getQuietHours = () => ({ enabled: false, start: "22:00", end: "07:00" });
          export const setQuietHours = () => {};
          export const sendTestBrowserNotification = () => true;
        `,
      },
    },
  );
  try {
    (view.window as unknown as { __SHELLEY_INIT__?: Record<string, unknown> }).__SHELLEY_INIT__ = {
      exe_notify_available: true,
    };
    for (let i = 0; i < 4; i++) await view.flush();
    assert.equal(
      view.container.textContent?.includes("exe.dev"),
      false,
      "exe.dev push notifications section removed",
    );
    const faviconToggle = Array.from(view.container.querySelectorAll("button")).find(
      (b) => b.getAttribute("aria-labelledby") && b.getAttribute("aria-pressed") === "true" && b.textContent?.trim() === "On",
    );
    assert.ok(faviconToggle, "Favicon toggle has aria-labelledby and aria-pressed");
    const serverToggle = view.container.querySelector('button[aria-labelledby="channel-title-ch1"]');
    assert.equal(serverToggle?.getAttribute("aria-pressed"), "true", "Server channel toggle has aria-labelledby and aria-pressed");
    const deleteBtn = view.container.querySelector('button[aria-label="Delete Ops Webhook"]');
    assert.ok(deleteBtn, "icon-only delete button has descriptive aria-label");
  } finally {
    view.close();
  }
});

await run("OnboardingPage uses VaxTui branding", async () => {
  const view = await mountVueComponent(
    "src/vue/components/OnboardingPage.vue",
    { status: { complete: false, has_ready_models: true, needs_onboarding: true } },
    {
      moduleStubs: {
        "primevue/button": BUTTON_STUB,
      },
    },
  );
  try {
    await view.flush();
    assert.ok(view.container.textContent?.includes("Set up VaxTui"), "heading uses VaxTui");
    assert.ok(view.container.textContent?.includes("Start using VaxTui"), "CTA uses VaxTui");
    assert.equal(view.container.textContent?.includes("Shelley"), false, "no Shelley branding left");
  } finally {
    view.close();
  }
});

await run("ChatOverflowMenu omits Check for New Version and update dot", async () => {
  const view = await mountVueComponent(
    "src/vue/components/ChatOverflowMenu.vue",
    {
      hasCwd: true,
      showDirectory: false,
      cwd: "/repo",
      links: [],
      canArchive: false,
      canMarkUnread: false,
      canExport: false,
      hasUpdate: true,
      messageUser: false,
      canMove: false,
      sshHost: "",
    },
    {
      childStubs: {
        "Modal.vue": MODAL_STUB,
        "OverflowDotsIcon.vue": "export default { template: '<span />' };",
      },
      moduleStubs: {
        "primevue/button": BUTTON_STUB,
        "primevue/selectbutton": "export default { render() { return null; } };",
        "primevue/popover": "import { h } from 'vue'; export default { render() { return h('div', this.$slots.default?.()); } };",
      },
    },
  );
  try {
    await view.flush();
    assert.equal(view.container.querySelector(".version-update-dot"), null, "no update dot");
    assert.equal(
      view.container.textContent?.includes("Check for New Version"),
      false,
      "Check for New Version item removed",
    );
  } finally {
    view.close();
  }
});

await run("DiffViewer is a modal dialog with labeled file select, aria-pressed toggles, and commit listbox navigation", async () => {
  const prevResizeObserver = globalThis.ResizeObserver;
  globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
  const view = await mountVueComponent(
    "src/vue/components/DiffViewer.vue",
    { cwd: "/repo", isOpen: true },
    {
      childStubs: {
        "CommitPicker.vue": "export default { render() { return null; } };",
        "RangeToggle.vue": "export default { render() { return null; } };",
        "DirectoryPickerModal.vue": "export default { render() { return null; } };",
        "DiffFileTree.vue": "export default { render() { return null; } };",
        "CommentDialog.vue": "export default { render() { return null; } };",
        "CommitTourView.vue": "export default { render() { return null; } };",
        "CommitTourContents.vue": "export default { render() { return null; } };",
        "CommitTourAction.vue": "export default { render() { return null; } };",
        "ReviewRecordButton.vue": "export default { render() { return null; } };",
        "ReviewRecordingBar.vue": "export default { render() { return null; } };",
        "ReviewRecordingStatus.vue": "export default { render() { return null; } };",
      },
      moduleStubs: {
        "../../services/monaco": "export function loadMonaco() { return new Promise(() => {}); }",
        "../../services/api": `
          export const api = {
            getGitDiffs: () => Promise.resolve({
              gitRoot: "/repo",
              diffs: [
                { id: "working", message: "Working Changes", filesCount: 1, additions: 1, deletions: 0 },
                { id: "abc12345", message: "First commit", filesCount: 1, additions: 1, deletions: 0 },
              ],
            }),
            getGitDiffFiles: () => Promise.resolve([
              { path: "a.ts", status: "modified", additions: 1, deletions: 0 },
            ]),
            getGitCommitMessages: () => Promise.resolve([]),
            getGitFileDiff: () => Promise.resolve({
              path: "a.ts",
              oldContent: "old",
              newContent: "new",
            }),
          };
        `,
      },
    },
  );
  try {
    for (let i = 0; i < 6; i++) await view.flush();
    const dialog = view.container.querySelector<HTMLElement>(".diff-viewer-container");
    assert.equal(dialog?.getAttribute("role"), "dialog", "DiffViewer has role=dialog");
    assert.equal(dialog?.getAttribute("aria-modal"), "true", "DiffViewer is aria-modal");
    assert.equal(dialog?.getAttribute("aria-label"), "Diff viewer", "DiffViewer has aria-label");

    const fileSelect = view.container.querySelector<HTMLSelectElement>("select.diff-viewer-select");
    assert.ok(fileSelect, "file select renders");
    const label = fileSelect.id
      ? view.container.querySelector(`label[for="${fileSelect.id}"]`)
      : null;
    assert.ok(
      label || fileSelect.getAttribute("aria-label"),
      "file select is associated with a label or aria-label",
    );

    const commentBtn = view.container.querySelector<HTMLButtonElement>('button[aria-label="Comment mode"]');
    const editBtn = view.container.querySelector<HTMLButtonElement>('button[aria-label="Edit mode"]');
    assert.equal(commentBtn?.getAttribute("aria-pressed"), "true", "Comment mode has aria-pressed=true");
    assert.equal(editBtn?.getAttribute("aria-pressed"), "false", "Edit mode has aria-pressed=false");

    // Switch to sidebar layout and verify commit listbox semantics + arrow navigation.
    const showSidebarBtn = view.container.querySelector<HTMLButtonElement>('button[aria-label="Show sidebar"]');
    showSidebarBtn?.click();
    await view.flush();
    const listbox = view.container.querySelector<HTMLElement>('ul[role="listbox"][aria-label="Commits"]');
    assert.ok(listbox, "sidebar renders commit listbox");
    const listItems = listbox.querySelectorAll("li");
    for (const li of listItems) {
      assert.equal(li.getAttribute("role"), "none", "li wrappers have role=none inside listbox");
    }
    const options = listbox.querySelectorAll<HTMLButtonElement>('button[role="option"]');
    assert.equal(options.length, 2, "two commit options render");
    assert.equal(options[0].getAttribute("tabindex"), "0", "selected commit option has tabindex=0");
    assert.equal(options[1].getAttribute("tabindex"), "-1", "other commit option has tabindex=-1");
    options[0].focus();
    listbox.dispatchEvent(new view.window.KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true, cancelable: true }));
    await view.flush();
    assert.equal(view.document.activeElement, options[1], "ArrowDown moves focus to next commit option");
    assert.equal(options[1].getAttribute("tabindex"), "0", "focused commit option becomes roving tab stop");
  } finally {
    view.close();
    globalThis.ResizeObserver = prevResizeObserver;
  }
});

await run("ProfilesModal spells out the resolved default model name", async () => {
  const prevInit = (globalThis as unknown as { window?: { __SHELLEY_INIT__?: Record<string, unknown> } }).window?.__SHELLEY_INIT__;
  const view = await mountVueComponent(
    "src/vue/components/ProfilesModal.vue",
    {
      isOpen: true,
      models: [{ id: "claude-sonnet", display_name: "Claude Sonnet", ready: true }],
      tools: [],
      current: "default",
      modified: false,
      onUse: () => {},
      onSaved: () => {},
      locked: false,
    },
    {
      childStubs: {
        "Modal.vue": MODAL_STUB,
        "ModelPicker.vue": "export default { render() { return null; } };",
        "SystemPromptEditor.vue": "export default { render() { return null; } };",
        "ToolSettings.vue": "export default { render() { return null; } };",
      },
      moduleStubs: {
        "primevue/button": BUTTON_STUB,
        "./selectedModel": `export function serverDefaultModel() { return "claude-sonnet"; }`,
        "../composables/profiles": `
          import { ref } from "vue";
          export function useProfiles() {
            return {
              profiles: ref([{ name: "default", builtin: true, default: true, user_edited: false, model: "", thinking_level: "", tool_overrides: {}, compact_nudge_tokens: 0, cache_keep_warm_minutes: 0, system_prompt: "" }]),
              reloadProfiles: () => Promise.resolve(),
            };
          }
          export function settingsOf(p) {
            return { model: p.model || "", thinking_level: "", tool_overrides: {}, compact_nudge_tokens: 0, cache_keep_warm_minutes: 0, system_prompt: "" };
          }
        `,
      },
    },
  );
  try {
    await view.flush();
    const editBtn = view.container.querySelector<HTMLButtonElement>('button[data-action="edit"]');
    editBtn?.click();
    await view.flush();
    assert.ok(
      view.container.textContent?.includes("Server default (Claude Sonnet)"),
      "ProfilesModal spells out resolved default model",
    );
  } finally {
    view.close();
    if (prevInit !== undefined && (globalThis as unknown as { window?: { __SHELLEY_INIT__?: Record<string, unknown> } }).window) {
      (globalThis as unknown as { window: { __SHELLEY_INIT__?: Record<string, unknown> } }).window.__SHELLEY_INIT__ = prevInit;
    }
  }
});
