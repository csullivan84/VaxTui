<!-- Vue port of src/App.tsx. Owns global state: conversation list,
     current/viewed conversation, drawer, command palette + modals, ephemeral
     terminals, the global SSE stream, URL/slug sync, page title, and global
     keyboard shortcuts. Renders ConversationDrawer, ChatInterface,
     CommandPalette and the modals.

     Worker pool: the React App wrapped everything in @pierre/diffs
     WorkerPoolContextProvider. PatchTool.vue uses the @pierre/diffs SSR
     (synchronous) API and needs no worker pool, so no provider is rendered
     here. -->
<template>
  <StatusAnnouncer
    :chat-active="chatAnnouncerState.active && !herdsRouteActive"
    :agent-working="chatAnnouncerState.agentWorking"
    :interrupted="chatAnnouncerState.interrupted"
    :stream-status="streamStatus"
    :error="chatAnnouncerState.error"
    :tools-completed="chatAnnouncerState.toolsCompleted"
    :assistant-preview="chatAnnouncerState.assistantPreview"
    :turn-cancelled="chatAnnouncerState.turnCancelled"
    :tool-stats="chatAnnouncerState.toolStats"
    :cancelled-subagents="chatAnnouncerState.cancelledSubagents"
    :still-running="chatAnnouncerState.stillRunning"
  />

  <div v-if="onboardingLoading" class="loading-container">
    <div class="loading-content">
      <div class="spinner" style="margin: 0 auto 1rem" />
      <p class="text-secondary">Loading VaxTui…</p>
    </div>
  </div>

  <div v-else-if="onboardingError" class="error-container" role="alert" aria-live="assertive">
    <div class="error-content">
      <p class="error-message" style="margin-bottom: 1rem">{{ onboardingError }}</p>
      <Button label="Retry" @click="loadOnboarding" />
    </div>
  </div>

  <OnboardingPage
    v-else-if="onboardingStatus && (!onboardingStatus.complete || showProviderSetup)"
    :status="onboardingStatus"
    @complete="handleOnboardingComplete"
  />

  <!-- Loading gate. The stream can deliver the list before the first load
       has it and can pick the conversation to show (the URL's, say); showing
       the app then would open a new conversation's composer for the user to
       type into. -->
  <div
    v-else-if="!listLoaded || workspaceLoading || (loading && conversations.length === 0)"
    class="loading-container"
  >
    <div class="loading-content">
      <div class="spinner" style="margin: 0 auto 1rem" />
      <p class="text-secondary">{{ t("loading") }}</p>
    </div>
  </div>

  <div
    v-else-if="error && (conversations.length === 0 || !currentWorkspace)"
    class="error-container"
    role="alert"
    aria-live="assertive"
  >
    <div class="error-content">
      <p class="error-message" style="margin-bottom: 1rem">{{ error }}</p>
      <Button :label="t('retry')" @click="retryStartup" />
    </div>
  </div>

  <template v-else>
    <div v-if="banner" class="top-banner" :title="banner">{{ banner }}</div>
    <div v-if="uiUpdated" class="update-bar" role="status">
      {{ t("shelleyUpdated") }}
      <button type="button" class="text-button" @click="reloadPage">{{ t("reloadPage") }}</button>
    </div>
    <div class="app-container">
      <ConversationDrawer
        :is-open="drawerOpen"
        :is-collapsed="drawerCollapsed"
        :conversations="drawerConversations"
        :ephemeral-terminals="ephemeralTerminals"
        :current-conversation-id="drawerCurrentConversationId"
        :viewed-conversation="viewedConversation"
        :show-active-trigger="showActiveTrigger"
        :message-sent-trigger="messageSentTrigger"
        @open="drawerOpen = true"
        @close="drawerOpen = false"
        @toggle-collapse="toggleDrawerCollapsed"
        @select-conversation="selectConversation"
        @new-conversation="startNewConversation"
        @removed="handleConversationRemoved"
        @unarchived="handleConversationUnarchived"
        @renamed="handleConversationRenamed"
        :mark-unread="markUnread"
        @open-herds="navigateHerd(null)"
        @pointerenter="drawerHovered = true"
        @pointerleave="onDrawerPointerLeave"
      />

      <main class="main-content">
        <HerdsPage
          v-if="herdsRouteActive"
          :herd-id="herdsRouteId"
          :conversations="topLevelConversations"
          @back="leaveHerds"
          @navigate-herd="navigateHerd"
          @open-conversation="openConversationFromHerd"
          @terminals-closed="removeClosedTerminals"
        />
        <WorkspaceShell
          v-else
          v-model:active-pane="workspacePane"
          :cwd="workspaceCwd"
          :workspace="currentWorkspace"
          :workspaces="workspaces"
          :open-request="workspaceOpenRequest"
          @change-directory="changeWorkspaceDirectory"
          @select-workspace="selectWorkspaceById"
          @open-diff="diffViewerTrigger++"
        >
          <ChatInterface
            ref="chatInterfaceRef"
            :conversation-id="currentConversationId"
            :workspace-id="currentWorkspace?.id"
            :stream-status="streamStatus"
            :resource-statuses="Object.values(resourceStatuses)"
            :on-resource-status="applyResourceStatus"
            :hook-health="hookHealth"
            :on-hook-health="applyHookHealth"
            :daily-spend="dailySpend"
            :reconnect-nonce="reconnectNonce"
            :on-open-drawer="() => (drawerOpen = true)"
            :on-new-conversation="startNewConversation"
            :on-select-conversation="selectConversation"
            :on-archive-conversation="archiveFromChat"
            :on-mark-unread="markShownUnread"
            :on-message-sent="handleMessageSent"
            :current-conversation="currentConversation"
            :on-conversation-update="updateConversation"
            :on-first-message="handleFirstMessage"
            :on-draft-created="onDraftCreated"
            :on-composer-input="onComposerInput"
            :on-composer-submit="onComposerSubmit"
            :on-composer-create="onComposerCreate"
            :on-distill-new-generation="handleDistillNewGeneration"
            :most-recent-cwd="workspaceCwd"
            :is-drawer-collapsed="drawerCollapsed"
            :on-toggle-drawer-collapse="toggleDrawerCollapsed"
            :open-diff-viewer-trigger="diffViewerTrigger"
            :open-git-graph-trigger="gitGraphTrigger"
            :open-terminal-trigger="terminalTrigger"
            :models-refresh-trigger="modelsRefreshTrigger"
            :cwd-sync-trigger="cwdSyncTrigger"
            :on-cwd-change="setWorkspaceDirectory"
            :on-open-models-modal="(mode = 'manage') => (modelsModalMode = mode)"
            :on-open-mcp-servers-modal="() => (mcpServersModalOpen = true)"
            :on-open-file-finder="openFileFinder"
            :on-open-command-palette="() => (commandPaletteOpen = true)"
            :on-terminal-auto-focus="openTerminalWorkbench"
            :get-selected-terminal-id="() => workbenchRef?.getSelectedTerminalId() ?? null"
            :on-reveal-chat="() => (workspacePane = 'chat')"
            :set-ephemeral-terminals="setEphemeralTerminals"
            :navigate-user-message-trigger="navigateUserMessageTrigger"
            :scroll-to-bottom-trigger="conversationSelectionTrigger"
            :on-conversation-unarchived="handleConversationUnarchived"
            :external-comment-text="editorCommentText"
          />
          <template #workbench="{ openRequest, active, onSaved }">
            <WorkspaceWorkbench
              ref="workbenchRef"
              :cwd="workspaceCwd"
              :open-request="openRequest"
              :active="active"
              :terminals="conversationTerminals"
              :conversation-id="currentConversationId"
              :workspace-id="currentWorkspace?.id"
              :auto-focus-id="terminalAutoFocusId"
              @comment="onEditorComment"
              @saved="onSaved"
              @attached="handleTerminalAttached"
              @close="handleTerminalClose"
              @scope-change="handleTerminalScopeChange"
              @scope-error="(message) => announceA11y(message, 'assertive')"
              @insert-into-input="handleTerminalInsert"
              @auto-focus-consumed="handleTerminalAutoFocusConsumed"
              @active-terminal-exited="focusMessageInputIfUnfocused"
            />
          </template>
        </WorkspaceShell>
      </main>

      <CommandPalette
        :is-open="commandPaletteOpen"
        :conversations="topLevelConversations"
        :current-conversation="currentConversation || null"
        :cwd="workspaceCwd"
        :has-cwd="commandPaletteHasCwd"
        :can-record-audio="chatInterfaceRef?.canRecordAudio ?? false"
        :can-record-screen="chatInterfaceRef?.canRecordScreen ?? false"
        @record="beginRecording"
        @close="onCommandPaletteClose"
        @new-conversation="
          () => {
            startNewConversation();
            commandPaletteOpen = false;
          }
        "
        @new-conversation-with-cwd="
          (cwd) => {
            startNewConversationWithCwd(cwd);
            commandPaletteOpen = false;
          }
        "
        @set-conversation-cwd="
          (cwd) => {
            setConversationCwd(cwd);
            commandPaletteOpen = false;
          }
        "
        @select-conversation="
          (c) => {
            selectConversation(c);
            commandPaletteOpen = false;
          }
        "
        @archive-conversation="archiveFromPalette"
        @draft-goal="chatInterfaceRef?.draftGoalCommand()"
        @focus-running-work="chatInterfaceRef?.focusRunningWork()"
        @move-machine="chatInterfaceRef?.openMoveMachine()"
        @send-message="(text) => void chatInterfaceRef?.sendMessage(text)"
        @open-diff-viewer="
          () => {
            diffViewerTrigger++;
            commandPaletteOpen = false;
          }
        "
        @open-git-graph="
          () => {
            gitGraphTrigger++;
            commandPaletteOpen = false;
          }
        "
        @open-terminal="
          () => {
            terminalTrigger++;
            commandPaletteOpen = false;
          }
        "
        @open-herds="
          () => {
            navigateHerd(null);
            commandPaletteOpen = false;
          }
        "
        @open-file-finder="openFileFinder"
        @open-models-modal="
          () => {
            modelsModalMode = 'manage';
            commandPaletteOpen = false;
          }
        "
        @open-mcp-servers-modal="
          () => {
            mcpServersModalOpen = true;
            commandPaletteOpen = false;
          }
        "
        @open-notifications-modal="
          () => {
            notificationsModalOpen = true;
            commandPaletteOpen = false;
          }
        "
        @open-feature-flags-modal="
          () => {
            featureFlagsModalOpen = true;
            commandPaletteOpen = false;
          }
        "
        @open-secrets-modal="
          () => {
            secretsModal = { target: null };
            commandPaletteOpen = false;
          }
        "
        @open-favicon-emoji-picker="
          () => {
            faviconEmojiPickerOpen = true;
            commandPaletteOpen = false;
          }
        "
        @next-conversation="navigateToNextConversation"
        @previous-conversation="navigateToPreviousConversation"
        @next-user-message="navigateToNextUserMessage"
        @previous-user-message="navigateToPreviousUserMessage"
        @jump-to-last="(kind) => nextTick(() => chatInterfaceRef?.jumpToLast(kind))"
      />

      <ModelsModal
        :mode="modelsModalMode"
        @close="
          () => {
            modelsModalMode = null;
            focusMessageInputIfUnfocused();
          }
        "
        @models-changed="modelsRefreshTrigger++"
        @open-providers="openProviderSetup"
      />

      <McpServersModal
        :is-open="mcpServersModalOpen"
        :login-result="mcpLoginResult"
        @close="
          () => {
            mcpServersModalOpen = false;
            mcpLoginResult = null;
            focusMessageInputIfUnfocused();
          }
        "
      />

      <NotificationsModal
        :is-open="notificationsModalOpen"
        @close="
          () => {
            notificationsModalOpen = false;
            focusMessageInputIfUnfocused();
          }
        "
      />

      <FeatureFlagsModal
        :is-open="featureFlagsModalOpen"
        @close="
          () => {
            featureFlagsModalOpen = false;
            focusMessageInputIfUnfocused();
          }
        "
      />

      <SecretsModal
        :is-open="secretsModal !== null"
        :target="secretsModal?.target"
        @close="closeSecretsModal"
      />

      <FaviconEmojiPicker
        :is-open="faviconEmojiPickerOpen"
        @close="
          () => {
            faviconEmojiPickerOpen = false;
            focusMessageInputIfUnfocused();
          }
        "
      />

      <FileFinderModal
        :is-open="fileFinderOpen"
        :initial-dir="finderDir"
        @close="closeFileFinder"
        @select="openFileInEditor"
      />

      <div v-if="drawerOpen" class="backdrop hide-on-desktop" @click="drawerOpen = false" />
    </div>

    <!-- Recomputation-counter overlay (performance-hud flag). -->
    <PerfHud v-if="perfHudEnabled" />
  </template>
</template>

<script setup lang="ts">
import {
  computed,
  nextTick,
  reactive,
  onMounted,
  onUnmounted,
  provide,
  ref,
  watch,
  shallowRef,
} from "vue";
import ChatInterface from "./components/ChatInterface.vue";
import type { RecordingMode } from "./components/recordingDestination";
import { isImeComposing } from "../utils/imeComposing";
import {
  comboMatches,
  hasOpenDialog,
  isInsideTerminal,
  isMac,
  matchChatInterfaceAction,
  MENU_COMBOS,
  terminalOwnsKey,
} from "../utils/menuShortcuts";
import ConversationDrawer from "./components/ConversationDrawer.vue";
import CommandPalette from "./components/CommandPalette.vue";
import HerdsPage from "./components/HerdsPage.vue";
import ModelsModal from "./components/ModelsModal.vue";
import McpServersModal from "./components/McpServersModal.vue";
import NotificationsModal from "./components/NotificationsModal.vue";
import StatusAnnouncer from "./components/StatusAnnouncer.vue";
import FeatureFlagsModal from "./components/FeatureFlagsModal.vue";
import SecretsModal from "./components/SecretsModal.vue";
import FaviconEmojiPicker from "./components/FaviconEmojiPicker.vue";
import FileFinderModal from "./components/FileFinderModal.vue";
import OnboardingPage from "./components/OnboardingPage.vue";
import WorkspaceShell from "./components/WorkspaceShell.vue";
import WorkspaceWorkbench from "./components/WorkspaceWorkbench.vue";
import Button from "primevue/button";
import type { EphemeralTerminal } from "./components/terminalTypes";
import { focusMessageInput, focusMessageInputIfUnfocused } from "../utils/focusMessageInput";
import type { JumpKind } from "../utils/jumpTargets";
import { resolveAbsPath } from "../utils/absPath";
import {
  type Conversation,
  type ConversationWithState,
  type ConversationListPatchEvent,
  type ResourceKind,
  type ResourceStatus,
  type HookHealthStatus,
  type ChatRequest,
} from "../types";
import { api, ApiError, type OnboardingStatus, type Workspace } from "../services/api";
import {
  absorbUnreachable,
  serverReachable,
  serverUnreachable,
  unreachableSince,
} from "../services/serverReachability";
import {
  announceA11y,
  StatusAnnouncerStateKey,
  type StatusAnnouncerChatState,
} from "../services/a11yAnnouncer";
import { spendAnnouncement } from "../utils/dailySpend";
import type { DailySpendStatus } from "../generated-types";
import { ReadMarks } from "../utils/readMarks";
import { btwStore } from "../services/btwStore";
import { messageStore } from "../services/messageStore";
import {
  reduceConversationListPatch,
  type ConversationListState,
} from "../services/conversationListStream";
import { connectGlobalStream, type StreamStatus } from "../services/globalStream";
import { handleNotificationEvent } from "../services/notifications";
import { initializeA11yTrace } from "../services/a11yTrace";
import { initialDrawerCollapsed, saveDrawerCollapsedPreference } from "../utils/drawerStartup";
import { perfCount } from "../utils/perf";
import { useI18n } from "./composables/i18n";
import { ConversationsListKey, CurrentConversationIdKey } from "./composables/subagentLive";
import { WorkspaceContextKey } from "./composables/workspaceContext";
import { UiUpdatedKey } from "./composables/uiUpdated";
import {
  COMPOSER_ROW_ID,
  ComposerPreviewKey,
  withComposerRow,
  type ComposerRow,
} from "../utils/composerRow";
import { provideOpenFileEditor } from "./composables/fileEditor";
import { useFeatureFlag } from "./composables/featureFlags";
import { useMobileDrawerSwipe } from "./composables/mobileDrawerSwipe";
import PerfHud from "./components/PerfHud.vue";
import { applyHerdAttention } from "./composables/herdAttention";
import { applyMcpServerStatus } from "./composables/mcpStatus";

const perfHudEnabled = useFeatureFlag("performance-hud");

const { t } = useI18n();

// ---- URL/slug helpers ----
function isGeneratedId(slug: string | null): boolean {
  if (!slug) return true;
  return /^c[a-z0-9]+$/i.test(slug);
}
function getSlugFromPath(): string | null {
  const path = window.location.pathname;
  if (path.startsWith("/c/")) {
    const slug = path.slice(3);
    if (slug) return slug;
  }
  return null;
}
function isNewPath(): boolean {
  return window.location.pathname === "/new";
}
function isHerdsPath(): boolean {
  return window.location.pathname === "/herds" || window.location.pathname.startsWith("/herds/");
}
function getHerdIdFromPath(): string | null {
  const path = window.location.pathname;
  if (path === "/herds") return null;
  if (path.startsWith("/herds/")) {
    const id = path.slice("/herds/".length).split("/")[0];
    return id || null;
  }
  return null;
}

function getWorkspaceSlugFromPath(): string | null {
  const parts = window.location.pathname.split("/").filter(Boolean);
  if (parts.length !== 1) return null;
  const slug = parts[0];
  if (["new", "herds", "c", "api", "export", "debug", "version"].includes(slug)) return null;
  return slug;
}

// Captured BEFORE render so URL-updating effects don't clobber it.
const initialSlugFromUrl = getSlugFromPath();
const initialWorkspaceSlug = getWorkspaceSlugFromPath();
// The root is the workspace and a fresh Shelley query. Existing conversations
// are opened only through an explicit /c/:slug URL or the conversation drawer.
const initialIsNew = !getSlugFromPath();
const herdsRouteActive = ref(isHerdsPath());
const herdsRouteId = ref<string | null>(getHerdIdFromPath());

function navigateHerd(id: string | null) {
  herdsRouteActive.value = true;
  herdsRouteId.value = id;
  if (id) window.history.pushState({}, "", `/herds/${id}`);
  else window.history.pushState({}, "", "/herds");
  document.title = id ? `Herd - VaxTui` : "Herds - VaxTui";
}

function leaveHerds() {
  herdsRouteActive.value = false;
  herdsRouteId.value = null;
  window.history.pushState(
    {},
    "",
    currentWorkspace.value ? `/${currentWorkspace.value.slug}` : "/",
  );
  updatePageTitle(currentConversation.value);
}

function openConversationFromHerd(conversationId: string) {
  herdsRouteActive.value = false;
  herdsRouteId.value = null;
  const found = conversations.value.find((c) => c.conversation_id === conversationId);
  if (found) {
    selectConversation(found);
  } else {
    currentConversationId.value = conversationId;
    window.history.pushState({}, "", `/c/${conversationId}`);
  }
}

const closedTerminalIds = new Set<string>();

function removeClosedTerminals(termIds: string[]) {
  for (const id of termIds) closedTerminalIds.add(id);
  const closed = new Set(termIds);
  setEphemeralTerminals((prev) => prev.filter((term) => !term.termId || !closed.has(term.termId)));
}

function updateUrlWithSlug(conversation: Conversation | undefined) {
  const currentSlug = getSlugFromPath();
  let newSlug: string | null = null;
  if (conversation?.slug && !isGeneratedId(conversation.slug)) {
    newSlug = conversation.slug;
  } else if (conversation) {
    // Drafts, and new conversations until their slug arrives.
    newSlug = conversation.conversation_id;
  }
  if (currentSlug !== newSlug) {
    if (newSlug) window.history.replaceState({}, "", `/c/${newSlug}`);
    else if (currentWorkspace.value) {
      window.history.replaceState({}, "", `/${currentWorkspace.value.slug}`);
    } else window.history.replaceState({}, "", "/");
  }
}

function updatePageTitle(conversation: Conversation | undefined) {
  const hostname = window.__SHELLEY_INIT__?.hostname;
  const parts: string[] = [];
  if (conversation?.slug && !isGeneratedId(conversation.slug)) parts.push(conversation.slug);
  if (hostname) parts.push(hostname);
  parts.push("VaxTui");
  document.title = parts.join(" - ");
}

const banner = window.__SHELLEY_INIT__?.banner;
// The server runs a newer UI build; the update bar offers a reload.
const uiUpdated = ref(false);
provide(UiUpdatedKey, uiUpdated);
const reloadPage = () => window.location.reload();

const chatAnnouncerState = reactive<StatusAnnouncerChatState>({
  active: false,
  agentWorking: false,
  interrupted: false,
  error: null,
  toolsCompleted: 0,
  assistantPreview: "",
  turnCancelled: false,
  toolStats: null,
  cancelledSubagents: 0,
  stillRunning: "",
});
provide(StatusAnnouncerStateKey, chatAnnouncerState);

// ---- state ----
const conversations = shallowRef<ConversationWithState[]>([]);
const readMarks = reactive(new ReadMarks());

// The listed conversations, each marked unread, with its count of unread
// replies, while its latest reply or the user's unread mark is newer than this
// user's read time.
const markedConversations = computed(() =>
  conversations.value.map((c) =>
    readMarks.unreadTime(c)
      ? {
          ...c,
          unread: true,
          unread_at: readMarks.unreadMark(c.conversation_id),
          unread_count: unreadCount(c),
        }
      : c,
  ),
);
// Replies after the read cursor (the server keeps the last 10): at least 1
// when a reply is unread, and 0 for a conversation marked unread with none
// since.
function unreadCount(c: ConversationWithState) {
  const since = Math.max(readMarks.firstSeenAt ?? 0, readMarks.reads.get(c.conversation_id) ?? 0);
  const replies = (c.recent_reply_times ?? []).filter((t) => t > since).length;
  return (c.last_attention_at ?? 0) > since ? Math.max(1, replies) : replies;
}

const currentConversationId = ref<string | null>(null);
// Subagent tool widgets (SubagentTool.vue) join their slug against the live
// conversation list to show what the subagent is doing right now.
provide(ConversationsListKey, conversations);
provide(CurrentConversationIdKey, currentConversationId);
const viewedConversation = ref<Conversation | null>(null);
const drawerOpen = ref(false);
useMobileDrawerSwipe(drawerOpen);
watch(drawerOpen, (open) => {
  if (!open || !window.matchMedia("(max-width: 767px)").matches) return;
  document.querySelector<HTMLTextAreaElement>('[data-testid="message-input"]')?.blur();
});
// The drawer starts expanded unless the user collapsed it last time.
const drawerCollapsed = ref(initialDrawerCollapsed(localStorage));
const commandPaletteOpen = ref(false);
const diffViewerTrigger = ref(0);
const gitGraphTrigger = ref(0);
const terminalTrigger = ref(0);
const modelsModalMode = ref<"manage" | "add" | null>(null);
// The MCP login callback redirects to /?mcp_login=NAME, with &mcp_error=MSG if
// it failed (or only ?mcp_error=MSG): show that in the MCP Servers dialog.
const mcpLoginResult = ref(takeMcpLoginResult());
const mcpServersModalOpen = ref(mcpLoginResult.value !== null);
function takeMcpLoginResult() {
  const url = new URL(window.location.href);
  const name = url.searchParams.get("mcp_login");
  const error = url.searchParams.get("mcp_error");
  if (name === null && error === null) return null;
  url.searchParams.delete("mcp_login");
  url.searchParams.delete("mcp_error");
  window.history.replaceState(window.history.state, "", url);
  return { name, error };
}
const notificationsModalOpen = ref(false);
const featureFlagsModalOpen = ref(false);
// Open, on the secret whose pill was activated if any.
const secretsModal = ref<{ target: string | null } | null>(null);
// The pill that opened it, which gets focus back on close.
let secretPillOrigin: HTMLElement | null = null;
// Secret pills (SecretPill.vue, markdownRender.ts) are in rendered HTML too.
// A pill is a button, so Enter and Space reach here as clicks.
function openSecretPill(event: MouseEvent) {
  const pill = (event.target as Element | null)?.closest?.<HTMLElement>(".secret-pill");
  if (!pill?.dataset.secretId) return;
  event.preventDefault();
  secretPillOrigin = pill;
  secretsModal.value = { target: pill.dataset.secretId };
}
// Focus goes back to the pill, or one for the same secret if the message
// re-rendered meanwhile; opened from the palette, to the composer.
function closeSecretsModal() {
  const target = secretsModal.value?.target;
  const origin = secretPillOrigin;
  secretsModal.value = null;
  secretPillOrigin = null;
  setTimeout(() => {
    const pill = origin?.isConnected
      ? origin
      : target
        ? document.querySelector<HTMLElement>(
            `.secret-pill[data-secret-id="${CSS.escape(target)}"]`,
          )
        : null;
    if (pill) pill.focus();
    else focusMessageInputIfUnfocused();
  }, 0);
}
const faviconEmojiPickerOpen = ref(false);
// Fuzzy file finder (Cmd/Ctrl+P) + the generic editor it opens.
const fileFinderOpen = ref(false);
let fileFinderOrigin: HTMLElement | null = null;
const workspaceOpenRequest = ref<{ path: string; nonce: number } | null>(null);
const workspacePane = ref<"chat" | "files" | "workbench">("chat");
const terminalAutoFocusId = ref<string | null>(null);
// Comment submitted from the file editor's comment mode, to be injected into
// the chat message input. Fresh object per submit so the watcher always fires.
const editorCommentText = ref<{ text: string } | null>(null);
const modelsRefreshTrigger = ref(0);
const cwdSyncTrigger = ref(0);
const navigateUserMessageTrigger = ref(0);
const conversationSelectionTrigger = ref(0);
const loading = ref(true);
// The first load has the conversation list, or has failed.
const listLoaded = ref(false);
const error = ref<string | null>(null);
const ephemeralTerminals = ref<EphemeralTerminal[]>([]);
const streamStatus = ref<StreamStatus>("connected");
// Whether the global stream has reported itself open; streamStatus starts as
// connected before it reports.
let streamOpen = false;
// Server-wide low disk and memory notices. Each (re)connect's snapshot
// replaces them all, disk first, which also fixes the display order. It drops
// kinds the server no longer monitors and is accepted even with older
// revisions: those only order statuses of one kind from one server process,
// and a transition that could not be persisted (e.g. the disk was full) is
// lost on restart.
const resourceStatuses = ref<Partial<Record<ResourceKind, ResourceStatus>>>({});
function replaceResourceStatuses(statuses: ResourceStatus[]) {
  resourceStatuses.value = Object.fromEntries(statuses.map((status) => [status.kind, status]));
}
function applyResourceStatus(status: ResourceStatus) {
  const current = resourceStatuses.value[status.kind];
  if (current && status.revision < current.revision) return;
  resourceStatuses.value = { ...resourceStatuses.value, [status.kind]: status };
}
const hookHealth = ref<HookHealthStatus | null>(null);
function applyHookHealth(status: HookHealthStatus) {
  if (hookHealth.value && status.revision < hookHealth.value.revision) return;
  hookHealth.value = status;
}
// Today's estimated model spend against the daily limit. The warning and
// the limit are each spoken once a day, in any tab (see dailySpend.ts).
const SPEND_SPOKEN_KEY = "shelley_spend_spoken";
const dailySpend = ref<DailySpendStatus | null>(null);
watch(dailySpend, (status) => {
  if (!status) return;
  const said = spendAnnouncement(status, localStorage.getItem(SPEND_SPOKEN_KEY));
  if (!said) return;
  localStorage.setItem(SPEND_SPOKEN_KEY, said.spoken);
  announceA11y(said.text, said.politeness);
});
const reconnectNonce = ref(0);
const showActiveTrigger = ref(0);
const workspaces = ref<Workspace[]>([]);
const currentWorkspace = ref<Workspace | null>(null);
const workspaceLoading = ref(true);
const onboardingStatus = ref<OnboardingStatus | null>(null);
const onboardingLoading = ref(true);
const onboardingError = ref<string | null>(null);
const showProviderSetup = ref(false);
const messageSentTrigger = ref(0);

// ---- non-reactive refs ----
let initialSlugResolved = false;
let conversationListHash: string | null = null;
let globalStreamHandle: { forceReconnect: () => void; close: () => void } | null = null;

// setEphemeralTerminals supports both array and updater-function forms (parity
// with React's setState) so ChatInterface can call it like the React prop.
function setEphemeralTerminals(
  next: EphemeralTerminal[] | ((prev: EphemeralTerminal[]) => EphemeralTerminal[]),
) {
  ephemeralTerminals.value = typeof next === "function" ? next(ephemeralTerminals.value) : next;
}

// termId is null for a terminal the server ran without a persistent session.
function handleTerminalAttached(id: string, termId: string | null, closeOnExit: boolean) {
  setEphemeralTerminals((prev) =>
    prev.map((tm) =>
      tm.id !== id
        ? tm
        : termId === null
          ? { ...tm, unpersisted: true }
          : { ...tm, termId, closeOnExit },
    ),
  );
}

// Applied only after the server has persisted the new scope.
function handleTerminalScopeChange(id: string, conversationId: string | null) {
  setEphemeralTerminals((prev) =>
    prev.map((tm) => (tm.id === id ? { ...tm, conversationId } : tm)),
  );
}

function handleTerminalClose(id: string) {
  setEphemeralTerminals((prev) => {
    const tm = prev.find((x) => x.id === id);
    if (tm && tm.termId) {
      fetch(`/api/terminals/${encodeURIComponent(tm.termId)}`, { method: "DELETE" }).catch((err) =>
        console.warn("failed to delete terminal:", err),
      );
    }
    return prev.filter((x) => x.id !== id);
  });
}

function openTerminalWorkbench(id: string) {
  terminalAutoFocusId.value = id;
  workspacePane.value = "workbench";
}

function handleTerminalAutoFocusConsumed() {
  terminalAutoFocusId.value = null;
}

function handleTerminalInsert(text: string) {
  editorCommentText.value = { text };
  workspacePane.value = "chat";
}

// ---- composer row ----
// The new conversation or draft being composed here, shown in the drawer ahead
// of the server's list (see composerRow.ts). Changes only at milestones; the
// live text is a separate ref that just the composer's drawer row reads, so a
// keystroke doesn't re-render the drawer.
const composer = shallowRef<ComposerRow | null>(null);
const composerText = ref("");
let composerCwd: string | null = null;
// An unused placeholder, left by opening another row, stays (unselected) while
// the pointer is over the drawer, so rows don't shift under it mid-click.
const lingering = shallowRef<ComposerRow | null>(null);
let drawerHovered = false;
function onDrawerPointerLeave() {
  drawerHovered = false;
  if (!lingering.value) return;
  // The row goes; focus on it (VoiceOver's cursor following the pointer) moves
  // to the open conversation's row rather than falling to the page.
  const row = document.querySelector(`.drawer [data-conversation-id="${COMPOSER_ROW_ID}"]`);
  if (row?.contains(document.activeElement)) {
    document.querySelector<HTMLElement>(".drawer .conversation-item.active")?.focus();
  }
  lingering.value = null;
}
// Ids listed when a request creating the composed conversation went out, while
// any is pending (see withComposerRow).
const creating = shallowRef<ReadonlySet<string> | null>(null);
let pendingCreates = 0;
provide(ComposerPreviewKey, {
  leavable: computed(() => {
    const row = composer.value;
    return (
      row?.id === null &&
      row.sent === null &&
      creating.value === null &&
      !composerText.value.trim() &&
      conversations.value.some((c) => !c.parent_conversation_id)
    );
  }),
});
const drawerConversations = computed(() => {
  const list = withComposerRow(markedConversations.value, composer.value, creating.value);
  return lingering.value ? withComposerRow(list, lingering.value, null) : list;
});
// The Herds page shows no conversation, so no draft row is current there.
const drawerCurrentConversationId = computed(() =>
  herdsRouteActive.value
    ? currentConversationId.value
    : (currentConversationId.value ?? (composer.value ? COMPOSER_ROW_ID : null)),
);
function newComposer(id: string | null, cwd: string | null): ComposerRow {
  return { id, cwd, startedAt: new Date().toISOString(), sent: null, listed: false };
}
// The new-conversation view is a draft from the moment it opens; opening
// another conversation ends the composition.
watch(
  [currentConversationId, loading],
  ([id, isLoading]) => {
    const row = composer.value;
    if (id === null) {
      if (isLoading || row?.id === null) return;
      lingering.value = null;
      composer.value = newComposer(null, composerCwd);
    } else if (row && row.id !== id) {
      const unused = row.id === null && row.sent === null && !composerText.value.trim();
      if (unused && drawerHovered) lingering.value = row;
      composer.value = null;
    }
  },
  { immediate: true },
);
watch([conversations, composer], ([list, row]) => {
  if (row?.id && !row.listed && list.some((c) => c.conversation_id === row.id)) {
    composer.value = { ...row, listed: true };
  }
});

// Returns a function to call when the create request settles.
function onComposerCreate(): () => void {
  if (pendingCreates++ === 0) {
    creating.value = new Set(conversations.value.map((c) => c.conversation_id));
  }
  return () => {
    if (--pendingCreates === 0) creating.value = null;
  };
}

function onComposerInput(text: string, cwd: string | null) {
  composerCwd = cwd;
  const row = composer.value;
  if (row?.sent != null) return;
  composerText.value = text;
  const id = currentConversationId.value;
  if (row && row.id === id) {
    if (row.cwd !== cwd) composer.value = { ...row, cwd };
  } else if (id !== null) {
    composer.value = newComposer(id, cwd); // an opened draft
  }
}

// Returns a function that undoes the submission if the send fails.
function onComposerSubmit(text: string, cwd: string | null): () => void {
  const id = currentConversationId.value;
  const row = composer.value?.id === id ? composer.value : newComposer(id, cwd);
  const submitted = { ...row, sent: text };
  composer.value = submitted;
  return () => {
    const current = composer.value;
    if (current?.startedAt === submitted.startedAt && current.sent !== null) {
      composer.value = { ...current, sent: null };
    }
  };
}

// ---- derived ----
const topLevelConversations = computed(() =>
  conversations.value.filter((c) => !c.parent_conversation_id),
);

const currentConversation = computed<ConversationWithState | undefined>(() => {
  const found = conversations.value.find(
    (conv) => conv.conversation_id === currentConversationId.value,
  );
  if (found) return found;
  if (viewedConversation.value?.conversation_id === currentConversationId.value) {
    return {
      ...viewedConversation.value,
      working: false,
      subagent_count: 0,
      running_background_jobs: 0,
      max_sequence_id: 0,
    } as ConversationWithState;
  }
  return undefined;
});

// The open conversation is read once its tab is visible and focused: its
// latest reply time is acknowledged, which clears it on the user's devices.
const openUnreadTime = computed(() => {
  const c = currentConversation.value;
  return c ? readMarks.ackTime(c) : 0;
});
const pendingReads = new Set<string>();

async function acknowledgeOpenConversation() {
  const time = openUnreadTime.value;
  const id = currentConversationId.value;
  const key = `${id} ${time}`;
  if (!id || !time || pendingReads.has(key) || document.hidden || !document.hasFocus()) return;
  pendingReads.add(key);
  try {
    readMarks.read(await api.acknowledgeConversationRead(id, time));
  } finally {
    pendingReads.delete(key);
  }
}
// Two conversations can be unread through the same time.
watch([currentConversationId, openUnreadTime], acknowledgeOpenConversation);
// Showing another conversation (or none) ends the hold of a mark set while
// the shown one was open; opening that one again reads it.
watch(drawerCurrentConversationId, () => readMarks.release());

async function markUnread(id: string) {
  if (readMarks.marking.has(id)) return;
  readMarks.marking.add(id);
  try {
    readMarks.mark(await api.markConversationUnread(id), drawerCurrentConversationId.value);
    announceA11y(t("markedUnread"));
  } finally {
    readMarks.marking.delete(id);
  }
}
// The shown conversation's "Mark as unread", while it is read.
const markShownUnread = computed(() => {
  const c = currentConversation.value;
  return c && !c.is_draft && !c.archived && !readMarks.unreadTime(c)
    ? () => markUnread(c.conversation_id)
    : undefined;
});

// Writing in a conversation reads it, as opening it does.
function handleMessageSent(conversationId: string) {
  if (conversationId === readMarks.held) readMarks.release();
  if (conversationId === currentConversationId.value) messageSentTrigger.value++;
}

// Ordinary terminals belong to the active workspace. Herd membership
// supersedes workspace placement until the terminal is detached from the herd.
const conversationTerminals = computed(() =>
  ephemeralTerminals.value.filter(
    (terminal) => !terminal.herdId && terminal.workspaceId === currentWorkspace.value?.id,
  ),
);

const workspaceCwd = computed(
  () =>
    currentWorkspace.value?.path ||
    window.__SHELLEY_INIT__?.default_cwd ||
    window.__SHELLEY_INIT__?.home_dir ||
    "",
);
const commandPaletteHasCwd = computed(() => workspaceCwd.value !== "");
const finderDir = workspaceCwd;
provide(WorkspaceContextKey, { cwd: workspaceCwd, openFile: openFileInEditor });

// ---- navigation ----
function navigateToNextConversation() {
  const list = topLevelConversations.value;
  if (list.length === 0) return;
  const currentIndex = list.findIndex((c) => c.conversation_id === currentConversationId.value);
  const nextIndex = currentIndex < 0 ? 0 : Math.min(currentIndex + 1, list.length - 1);
  const next = list[nextIndex];
  currentConversationId.value = next.conversation_id;
  viewedConversation.value = next;
}
function navigateToPreviousConversation() {
  const list = topLevelConversations.value;
  if (list.length === 0) return;
  const currentIndex = list.findIndex((c) => c.conversation_id === currentConversationId.value);
  const prevIndex = currentIndex < 0 ? 0 : Math.max(currentIndex - 1, 0);
  const prev = list[prevIndex];
  currentConversationId.value = prev.conversation_id;
  viewedConversation.value = prev;
}
function navigateToNextUserMessage() {
  navigateUserMessageTrigger.value = Math.abs(navigateUserMessageTrigger.value) + 1;
}
function navigateToPreviousUserMessage() {
  navigateUserMessageTrigger.value = -(Math.abs(navigateUserMessageTrigger.value) + 1);
}

// ---- conversation list patch handling ----
// The conversation list and the hash it was produced under are a single
// coupled value: the patch stream is a strict old_hash->new_hash chain, so a
// patch may only be applied to the exact list its old_hash describes. The
// reactive `conversations` ref is the template's source of truth; we mirror it
// (plus the hash) into listState and only ever advance both together via
// commitListState. This matches the React app's coupled {list, hash} state so
// neither client can apply a patch built against new state onto a stale list.
function listStateNow(): ConversationListState {
  return { list: conversations.value, hash: conversationListHash };
}

function commitListState(next: ConversationListState) {
  conversations.value = next.list;
  conversationListHash = next.hash;
}

function recoverConversationListStream() {
  conversationListHash = null;
  globalStreamHandle?.forceReconnect();
}

function handleConversationListPatch(event: ConversationListPatchEvent) {
  perfCount("app.listPatch");
  const prev = conversations.value;
  const result = reduceConversationListPatch(listStateNow(), event);
  if (!result.ok) {
    if (result.reason === "hash-mismatch") {
      console.warn("conversation list patch hash mismatch; recovering via reconnect", {
        eventOldHash: result.eventOldHash,
        currentHash: conversationListHash,
      });
    } else {
      console.error(
        "failed to apply conversation list patch; recovering via reconnect",
        result.error,
        { patch: event.patch, prevLen: prev.length },
      );
    }
    recoverConversationListStream();
    return;
  }
  for (const removedId of result.removedIds) {
    const removed = prev.find((conversation) => conversation.conversation_id === removedId);
    void messageStore.delete(removedId);
    btwStore.clear(removedId, removed?.parent_conversation_id ?? undefined);
  }
  const previousSequence = new Map(
    prev.map((conv) => [conv.conversation_id, conv.max_sequence_id]),
  );
  messageStore.seedMaxSequenceIdsKnown(result.state.list);
  for (const conv of result.state.list) {
    // Seed from `working` — the list's authoritative working flag, which the
    // drawer indicator also renders — so the status bar and the conversation
    // list (the source of truth) never disagree.
    // A fast turn can publish only its final idle snapshot. Wake the chat
    // to clear its optimistic working indicator even if the store was idle.
    const prevSeq = previousSequence.get(conv.conversation_id);
    const completedWhileIdle = !conv.working && conv.max_sequence_id > (prevSeq ?? 0);
    messageStore.setAgentWorking(conv.conversation_id, conv.working, completedWhileIdle);
  }
  commitListState(result.state);
}

// ---- initial slug resolution ----
async function resolveInitialSlug(convs: Conversation[]): Promise<Conversation | null> {
  if (initialSlugResolved) return null;
  initialSlugResolved = true;
  const urlSlug = initialSlugFromUrl;
  if (!urlSlug) return null;
  const existingConv = convs.find((c) => c.slug === urlSlug || c.conversation_id === urlSlug);
  if (existingConv) return existingConv;
  try {
    const conv = await api.getConversationBySlug(urlSlug);
    if (conv) return conv;
  } catch (err) {
    console.error("Failed to resolve slug:", err);
  }
  window.history.replaceState({}, "", "/");
  return null;
}

let loadWhenReachable = false;
// Shelley answers again (e.g. restarted), seen by a poll before the stream's
// next retry: reconnect the stream now, and load what failed meanwhile.
watch(unreachableSince, (since) => {
  if (since !== null) return;
  if (streamStatus.value !== "connected") globalStreamHandle?.forceReconnect();
  if (loadWhenReachable) void loadConversations();
});

async function loadConversations() {
  loadWhenReachable = false;
  try {
    loading.value = true;
    error.value = null;
    const snapshot = await api.getConversationsSnapshot();
    messageStore.seedMaxSequenceIdsKnown(snapshot.conversations);
    const activeIds = snapshot.conversations.map((c) => c.conversation_id);
    void messageStore.pruneStale(activeIds, 7 * 24 * 60 * 60 * 1000);
    const streamHash = conversationListHash;
    if (!streamHash) {
      commitListState({ list: snapshot.conversations, hash: snapshot.hash });
    }
    const currentList = streamHash ? conversations.value : snapshot.conversations;
    listLoaded.value = true;
    const topLevel = currentList.filter((c) => !c.parent_conversation_id);

    const slugConv = await resolveInitialSlug(currentList);
    if (slugConv) {
      currentConversationId.value = slugConv.conversation_id;
      viewedConversation.value = slugConv;
    } else if (!initialIsNew && topLevel.length > 0) {
      currentConversationId.value = topLevel[0].conversation_id;
      viewedConversation.value = topLevel[0];
    }
  } catch (err) {
    // Shown once for the page; loads again when Shelley answers. Only while
    // the stream is not open (at page load it has not reported yet): an open
    // stream clears nothing, so show the error.
    if (!streamOpen && absorbUnreachable(err)) {
      loadWhenReachable = true;
      return;
    }
    console.error("Failed to load conversations:", err);
    // The server's reason (e.g. a full disk) beats a generic line.
    error.value = err instanceof ApiError ? err.message : t("failedToLoadConversations");
  } finally {
    loading.value = false;
    listLoaded.value = true;
  }
}

async function loadWorkspaces() {
  workspaceLoading.value = true;
  try {
    const available = await api.getWorkspaces();
    workspaces.value = available;
    let selected: Workspace | undefined;
    if (initialWorkspaceSlug) {
      selected = await api.getWorkspace(initialWorkspaceSlug);
    } else {
      const savedSlug = localStorage.getItem("shelley_selected_workspace");
      selected = available.find((workspace) => workspace.slug === savedSlug) || available[0];
    }
    if (!selected) {
      const initialPath =
        window.__SHELLEY_INIT__?.default_cwd || window.__SHELLEY_INIT__?.home_dir || "";
      if (!initialPath) throw new Error("VaxTui did not provide an initial workspace path");
      selected = await api.ensureWorkspace(initialPath);
      workspaces.value = [selected];
    }
    setCurrentWorkspace(selected, false);
    if (window.location.pathname === "/") {
      window.history.replaceState({}, "", `/${selected.slug}`);
    }
  } finally {
    workspaceLoading.value = false;
  }
}

async function loadOnboarding() {
  onboardingLoading.value = true;
  onboardingError.value = null;
  try {
    onboardingStatus.value = await api.getOnboarding();
  } catch (cause) {
    onboardingError.value =
      cause instanceof Error ? cause.message : "Failed to load VaxTui onboarding";
  } finally {
    onboardingLoading.value = false;
  }
}

function retryStartup() {
  error.value = null;
  void loadWorkspaces().catch((cause) => {
    error.value = cause instanceof Error ? cause.message : "Failed to load workspaces";
  });
  void loadConversations();
}

function handleOnboardingComplete(status: OnboardingStatus) {
  onboardingStatus.value = status;
  showProviderSetup.value = false;
  modelsRefreshTrigger.value++;
  startNewConversation();
}

function openProviderSetup() {
  modelsModalMode.value = null;
  showProviderSetup.value = true;
}

// ---- conversation actions ----
function startNewConversation() {
  currentConversationId.value = null;
  viewedConversation.value = null;
  workspacePane.value = "chat";
  const path = currentWorkspace.value ? `/${currentWorkspace.value.slug}` : "/new";
  window.history.replaceState({}, "", path);
  drawerOpen.value = false;
}

async function startNewConversationWithCwd(cwd: string) {
  if (!(await openWorkspacePath(cwd, true))) return;
  currentConversationId.value = null;
  viewedConversation.value = null;
  workspacePane.value = "chat";
  drawerOpen.value = false;
  cwdSyncTrigger.value++;
}

// Back to the unused new conversation left in the drawer, as it was.
function reopenLingering() {
  const row = lingering.value;
  lingering.value = null;
  if (row) composer.value = row;
  startNewConversation();
  if (row?.cwd && row.cwd !== workspaceCwd.value) {
    void openWorkspacePath(row.cwd, true).then((opened) => {
      if (opened) cwdSyncTrigger.value++;
    });
  }
}

function setConversationCwd(cwd: string) {
  void openWorkspacePath(cwd, false);
  const conv =
    conversations.value.find((c) => c.conversation_id === currentConversationId.value) ||
    (viewedConversation.value?.conversation_id === currentConversationId.value
      ? viewedConversation.value
      : null);
  if (conv?.is_draft) {
    api.updateDraft(conv.conversation_id, { cwd }).catch((err) => {
      console.debug("Could not persist draft cwd (likely already promoted):", err);
    });
  }
  cwdSyncTrigger.value++;
}

function selectConversation(conversation: Conversation) {
  herdsRouteActive.value = false;
  herdsRouteId.value = null;
  // The composer's placeholder row is the view already on screen, unless it
  // is one left lingering.
  if (conversation.conversation_id === COMPOSER_ROW_ID) {
    if (composer.value?.id === null) drawerOpen.value = false;
    else reopenLingering();
    return;
  }
  conversationSelectionTrigger.value++;
  currentConversationId.value = conversation.conversation_id;
  viewedConversation.value = conversation;
  workspacePane.value = "chat";
  if (conversation.cwd) void openWorkspacePath(conversation.cwd, false);
  drawerOpen.value = false;
}

function toggleDrawerCollapsed() {
  drawerCollapsed.value = !drawerCollapsed.value;
  saveDrawerCollapsedPreference(drawerCollapsed.value, localStorage);
}

function updateConversation(updatedConversation: Conversation) {
  if (updatedConversation.conversation_id === currentConversationId.value) {
    viewedConversation.value = updatedConversation;
  }
}

// An archived or deleted row left the drawer; if it was open, open its neighbor.
function handleConversationRemoved(conversationId: string, nextConversation?: Conversation | null) {
  const wasOpen = drawerCurrentConversationId.value === conversationId;
  if (conversationId !== COMPOSER_ROW_ID) {
    void messageStore.delete(conversationId);
    btwStore.clear(conversationId);
  }
  if (!wasOpen) return;
  if (nextConversation?.conversation_id === COMPOSER_ROW_ID) {
    reopenLingering();
    return;
  }
  const next =
    nextConversation ??
    conversations.value.find(
      (conv) => conv.conversation_id !== conversationId && !conv.parent_conversation_id,
    ) ??
    null;
  if (!next) {
    startNewConversation();
    return;
  }
  // A deleted placeholder goes at once rather than lingering under the pointer.
  if (conversationId === COMPOSER_ROW_ID) composer.value = null;
  currentConversationId.value = next.conversation_id;
  viewedConversation.value = next;
}

function handleConversationUnarchived(conversation: Conversation) {
  if (conversation.conversation_id === currentConversationId.value) {
    viewedConversation.value = conversation;
  }
  showActiveTrigger.value++;
}

function handleConversationRenamed(conversation: Conversation) {
  if (conversation.conversation_id === currentConversationId.value) {
    viewedConversation.value = conversation;
  }
}

async function archiveFromChat(conversationId: string) {
  await api.archiveConversation(conversationId);
  handleConversationRemoved(conversationId);
}

async function archiveFromPalette(conversationId: string) {
  try {
    await api.archiveConversation(conversationId);
    handleConversationRemoved(conversationId);
  } catch (err) {
    console.error("Failed to archive conversation:", err);
  }
}

function onDraftCreated(conversation: Conversation) {
  // The conversation-list patch can arrive after createDraft resolves. Keep
  // the returned draft as the current fallback before changing ids so
  // ChatInterface sees is_draft immediately and skips message loading without
  // fabricating an empty complete message cache.
  const id = conversation.conversation_id;
  const row = composer.value;
  composer.value =
    row && (row.id === null || row.id === id) ? { ...row, id } : newComposer(id, conversation.cwd);
  viewedConversation.value = conversation;
  currentConversationId.value = id;
}

function onCommandPaletteClose() {
  commandPaletteOpen.value = false;
  focusMessageInputIfUnfocused();
}

// Open the fuzzy file finder (also reachable via the command palette).
function openFileFinder() {
  const active = document.activeElement;
  fileFinderOrigin =
    active instanceof HTMLElement && !active.closest('[role="dialog"]') ? active : null;
  commandPaletteOpen.value = false;
  fileFinderOpen.value = true;
}

function closeFileFinder() {
  const origin = fileFinderOrigin;
  fileFinderOpen.value = false;
  fileFinderOrigin = null;
  void nextTick(() => {
    if (origin?.isConnected) origin.focus();
    else focusMessageInputIfUnfocused();
  });
}

// Finder selected a file: close it and open that path in the Workbench editor.
function openFileInEditor(absPath: string) {
  fileFinderOrigin = null;
  fileFinderOpen.value = false;
  workspaceOpenRequest.value = { path: absPath, nonce: Date.now() };
}

function setCurrentWorkspace(workspace: Workspace, navigate: boolean) {
  currentWorkspace.value = workspace;
  localStorage.setItem("shelley_selected_workspace", workspace.slug);
  const index = workspaces.value.findIndex((item) => item.id === workspace.id);
  if (index >= 0) {
    workspaces.value = workspaces.value.map((item) =>
      item.id === workspace.id ? workspace : item,
    );
  } else {
    workspaces.value = [workspace, ...workspaces.value];
  }
  if (navigate) window.history.pushState({}, "", `/${workspace.slug}`);
}

async function openWorkspacePath(path: string, navigate: boolean): Promise<boolean> {
  try {
    const workspace = await api.ensureWorkspace(path);
    setCurrentWorkspace(workspace, navigate);
    return true;
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : "Failed to open workspace";
    return false;
  }
}

function setWorkspaceDirectory(path: string) {
  void openWorkspacePath(path, false);
}

async function changeWorkspaceDirectory(path: string) {
  await startNewConversationWithCwd(path);
}

function selectWorkspaceById(id: string) {
  const workspace = workspaces.value.find((item) => item.id === id);
  if (!workspace) return;
  setCurrentWorkspace(workspace, true);
  startNewConversation();
}

// Open any file in the Workbench editor, from anywhere in the tree (patch tool
// cards, etc.). A successful patch records an absolute path, but a failed one
// carries only the path the agent passed, which may be relative; resolve those
// against the directory the agent ran in (the conversation's cwd, else the
// workspace's). /api/read-file requires a clean absolute path.
provideOpenFileEditor((path: string) => {
  const abs = resolveAbsPath(path, currentConversation.value?.cwd || workspaceCwd.value);
  if (abs) openFileInEditor(abs);
});

// A comment submitted from the file editor's comment mode: hand it to
// ChatInterface for injection into the message input.
function onEditorComment(text: string) {
  editorCommentText.value = { text };
  workspacePane.value = "chat";
}

async function handleFirstMessage(
  message: string,
  model: string,
  cwd?: string,
  conversationOptions?: ChatRequest["conversation_options"],
  skills?: string[],
  keepFoundSecrets?: boolean,
) {
  // The composer row stands in for the new conversation until the response
  // names it.
  const typed = composer.value?.id === null ? composer.value : null;
  const row = typed ?? newComposer(null, cwd ?? null);
  const pending: ComposerRow = { ...row, sent: row.sent ?? message };
  composer.value = pending;
  const settle = onComposerCreate();
  try {
    const response = await api.sendMessageWithNewConversation({
      message,
      model,
      cwd,
      conversation_options: conversationOptions,
      skills,
      keep_found_secrets: keepFoundSecrets || undefined,
    });
    const newConversationId = response.conversation_id;
    // The conversation list's patches can beat the response: a first turn
    // they already reported ended stays ended (no later patch would say so).
    const listed = conversations.value.find((c) => c.conversation_id === newConversationId);
    messageStore.setAgentWorking(newConversationId, listed?.working ?? true);
    if (composer.value === pending) {
      composer.value = { ...pending, id: newConversationId };
    }
    currentConversationId.value = newConversationId;
    handleMessageSent(newConversationId);
  } catch (err) {
    if (composer.value === pending) composer.value = typed && { ...typed, sent: null };
    console.error("Failed to send first message:", err);
    error.value = err instanceof Error ? err.message : "Failed to send message";
    throw err;
  } finally {
    settle();
  }
}

async function handleDistillNewGeneration(
  sourceConversationId: string,
  model: string,
  cwd?: string,
  method?: "default" | "compact",
  instructions?: string,
  keepFoundSecrets?: boolean,
) {
  try {
    // Compaction happens in place; don't touch currentConversationId here or
    // a user who navigated away mid-request gets pulled back.
    await api.distillNewGeneration(
      sourceConversationId,
      model,
      cwd,
      method,
      instructions,
      keepFoundSecrets,
    );
  } catch (err) {
    console.error("Failed to compact into new generation:", err);
    error.value = "Failed to compact conversation";
    throw err;
  }
}

const chatInterfaceRef = ref<InstanceType<typeof ChatInterface> | null>(null);
const workbenchRef = ref<InstanceType<typeof WorkspaceWorkbench> | null>(null);
function beginRecording(mode: RecordingMode) {
  // The palette can open over another modal; don't hide a live recorder behind it.
  if (document.querySelector('[role="dialog"], [role="alertdialog"]')) return;
  commandPaletteOpen.value = false;
  void chatInterfaceRef.value?.beginRecording(mode);
}

// ---- global keyboard shortcuts (incl. Ctrl+M chord) ----
const CHORD_JUMPS: Record<string, JumpKind> = { r: "reply", e: "error", t: "tool" };
let chordPending = false;
let chordTimer: number | null = null;
function clearChord() {
  chordPending = false;
  if (chordTimer !== null) {
    clearTimeout(chordTimer);
    chordTimer = null;
  }
}

function handleKeyDown(e: KeyboardEvent) {
  if (e.defaultPrevented || isImeComposing(e) || terminalOwnsKey(e)) {
    clearChord();
    return;
  }
  if (!chordPending && !e.ctrlKey && !e.metaKey && !e.altKey) return;
  const dialogOpen = hasOpenDialog();
  if (dialogOpen) clearChord();
  const recordingMode = comboMatches(e, MENU_COMBOS.recordAudio)
    ? "microphone"
    : comboMatches(e, MENU_COMBOS.recordScreen)
      ? "screen"
      : null;
  if (recordingMode) {
    e.preventDefault();
    clearChord();
    if (!e.repeat) beginRecording(recordingMode);
    return;
  }

  if (chordPending) {
    clearChord();
    if (e.key === "n" || e.key === "N") {
      e.preventDefault();
      navigateToNextUserMessage();
      return;
    }
    if (e.key === "p" || e.key === "P") {
      e.preventDefault();
      navigateToPreviousUserMessage();
      return;
    }
    const jump = CHORD_JUMPS[e.key.toLowerCase()];
    if (jump) {
      e.preventDefault();
      void chatInterfaceRef.value?.jumpToLast(jump);
      return;
    }
    return;
  }

  if (!dialogOpen && e.ctrlKey && !e.metaKey && !e.altKey && (e.key === "m" || e.key === "M")) {
    e.preventDefault();
    chordPending = true;
    chordTimer = window.setTimeout(clearChord, 1500);
    return;
  }

  if (isMac && e.ctrlKey && !e.metaKey) return;
  const modifierPressed = isMac ? e.metaKey : e.ctrlKey;

  if (modifierPressed && e.key === "k") {
    e.preventDefault();
    commandPaletteOpen.value = !commandPaletteOpen.value;
    return;
  }

  // Cmd/Ctrl+P opens the fuzzy file finder (overrides the browser's print
  // shortcut, which all major browsers let us preventDefault).
  if (comboMatches(e, MENU_COMBOS.editFile)) {
    e.preventDefault();
    openFileFinder();
    return;
  }

  if (dialogOpen) return;

  if (e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey && e.key === "ArrowDown") {
    e.preventDefault();
    navigateToNextConversation();
    return;
  }

  if (e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey && e.key === "ArrowUp") {
    e.preventDefault();
    navigateToPreviousConversation();
    return;
  }
}

// Ctrl+` from a Workbench terminal goes back to the chat's composer. Reserve
// the chord before xterm encodes it for the shell; ChatInterface handles it
// everywhere else (open or focus the selected terminal).
function handleTerminalShortcut(e: KeyboardEvent) {
  if (herdsRouteActive.value || !isInsideTerminal(e)) return;
  if (e.defaultPrevented || isImeComposing(e) || matchChatInterfaceAction(e) !== "terminal") return;
  e.preventDefault();
  e.stopPropagation();
  if (e.repeat || hasOpenDialog()) return;
  workspacePane.value = "chat";
  void nextTick(focusMessageInput);
}

// ---- popstate (back/forward + SubagentTool navigation) ----
async function handlePopState() {
  if (isHerdsPath()) {
    herdsRouteActive.value = true;
    herdsRouteId.value = getHerdIdFromPath();
    return;
  }
  herdsRouteActive.value = false;
  herdsRouteId.value = null;
  const workspaceSlug = getWorkspaceSlugFromPath();
  if (workspaceSlug) {
    try {
      setCurrentWorkspace(await api.getWorkspace(workspaceSlug), false);
      currentConversationId.value = null;
      viewedConversation.value = null;
    } catch (cause) {
      error.value = cause instanceof Error ? cause.message : "Failed to open workspace";
    }
    return;
  }
  if (isNewPath()) {
    currentConversationId.value = null;
    viewedConversation.value = null;
    return;
  }
  const slug = getSlugFromPath();
  if (!slug) return;
  const existingConv = conversations.value.find(
    (c) => c.slug === slug || c.conversation_id === slug,
  );
  if (existingConv) {
    currentConversationId.value = existingConv.conversation_id;
    viewedConversation.value = existingConv;
    return;
  }
  try {
    const conv = await api.getConversationBySlug(slug);
    if (conv) {
      currentConversationId.value = conv.conversation_id;
      viewedConversation.value = conv;
    }
  } catch (err) {
    console.error("Failed to navigate to conversation:", err);
  }
}

// ---- page title + URL sync ----
watch(
  [currentConversationId, viewedConversation, conversations, herdsRouteActive],
  () => {
    if (herdsRouteActive.value) return;
    // The conversation its header shows: a cached copy of a renamed one
    // would put its old slug back in the URL.
    const currentConv = currentConversation.value;
    if (currentConv) {
      updatePageTitle(currentConv);
      updateUrlWithSlug(currentConv);
    }
  },
  { deep: false },
);

// ---- lifecycle ----
onMounted(() => {
  document.addEventListener("visibilitychange", acknowledgeOpenConversation);
  window.addEventListener("focus", acknowledgeOpenConversation);
  initializeA11yTrace();
  void loadOnboarding();
  void loadWorkspaces().catch((cause) => {
    error.value = cause instanceof Error ? cause.message : "Failed to load workspaces";
  });
  // Hydrate persistent terminals from the server.
  let cancelled = false;
  fetch("/api/terminals")
    .then((r) => (r.ok ? r.json() : []))
    .then(
      (
        rows: Array<{
          id: string;
          command: string;
          close_on_exit: boolean;
          cwd: string;
          conversation_id: string | null;
          created_at: string;
          owner_type?: "workspace" | "herd" | "unowned";
          workspace_id?: string;
          herd_id?: string;
          herd_name?: string;
        }>,
      ) => {
        if (cancelled || !Array.isArray(rows) || rows.length === 0) return;
        setEphemeralTerminals((prev) => {
          const have = new Set(prev.map((tm) => tm.termId).filter(Boolean));
          const restored: EphemeralTerminal[] = rows
            .filter(
              (r) =>
                r.owner_type === "workspace" &&
                !!r.workspace_id &&
                !have.has(r.id) &&
                !closedTerminalIds.has(r.id),
            )
            .map((r) => ({
              id: r.id,
              termId: r.id,
              command: r.command,
              closeOnExit: r.close_on_exit,
              cwd: r.cwd,
              conversationId: r.conversation_id ?? null,
              createdAt: new Date(r.created_at || Date.now()),
              workspaceId: r.workspace_id,
              herdId: r.owner_type === "herd" ? r.herd_id : undefined,
              herdName: r.owner_type === "herd" ? r.herd_name : undefined,
            }));
          return [...restored, ...prev];
        });
      },
    )
    .catch((err) => console.warn("failed to fetch persistent terminals:", err));
  terminalsHydrationCancel = () => {
    cancelled = true;
  };

  // Deduplicate startup conversation-list delivery: wait for the initial REST
  // snapshot to populate `conversationListHash` before opening /api/stream2 so
  // the server does not send a second full list snapshot over SSE.
  let unmounted = false;
  const startGlobalStream = () => {
    if (unmounted || globalStreamHandle) return;
    globalStreamHandle = connectGlobalStream({
      getHash: () => conversationListHash,
      onListPatch: handleConversationListPatch,
      onConversationReads: (reads) => readMarks.snapshot(reads, drawerCurrentConversationId.value),
      onConversationRead: (read) => readMarks.read(read),
      onConversationUnread: (mark) => readMarks.mark(mark, drawerCurrentConversationId.value),
      onNotificationEvent: handleNotificationEvent,
      onModelsChanged: () => modelsRefreshTrigger.value++,
      onStatusChange: (status) => {
        streamStatus.value = status;
        streamOpen = status === "connected";
        if (status === "connected") serverReachable();
        else serverUnreachable();
      },
      onResourceSnapshot: replaceResourceStatuses,
      onResourceStatus: applyResourceStatus,
      onHookHealthSnapshot: (status) => (hookHealth.value = status),
      onHookHealth: applyHookHealth,
      onDailySpend: (status) => (dailySpend.value = status),
      onHerdAttention: (status) => applyHerdAttention(status, currentConversationId.value),
      onMcpServerStatus: applyMcpServerStatus,
      onStaleBuild: () => (uiUpdated.value = true),
      onReconnect: () => {
        readMarks.reconnected();
        reconnectNonce.value++;
      },
    });
  };
  void loadConversations().finally(startGlobalStream);
  cancelStartupStream = () => {
    unmounted = true;
  };

  document.addEventListener("keydown", handleTerminalShortcut, true);
  document.addEventListener("keydown", handleKeyDown);
  document.addEventListener("click", openSecretPill);
  window.addEventListener("popstate", handlePopState);
});

let terminalsHydrationCancel: (() => void) | null = null;
let cancelStartupStream: (() => void) | null = null;

onUnmounted(() => {
  document.removeEventListener("visibilitychange", acknowledgeOpenConversation);
  window.removeEventListener("focus", acknowledgeOpenConversation);
  terminalsHydrationCancel?.();
  cancelStartupStream?.();
  globalStreamHandle?.close();
  globalStreamHandle = null;
  document.removeEventListener("keydown", handleTerminalShortcut, true);
  document.removeEventListener("keydown", handleKeyDown);
  document.removeEventListener("click", openSecretPill);
  window.removeEventListener("popstate", handlePopState);
  clearChord();
});
</script>
