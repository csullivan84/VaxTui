import type { DailySpendStatus } from "../generated-types";
import {
  Conversation,
  ConversationRead,
  ConversationUnreadMark,
  ConversationWithParticipants,
  ConversationWithState,
  ResourceKind,
  ResourceStatus,
  HookHealthStatus,
  StreamResponse,
  ChatRequest,
  BtwReaderDescriptor,
  CommitHighlights,
  GitDiffInfo,
  GitFileInfo,
  GitFileDiff,
  VersionInfo,
  CommitInfo,
  ConversationSettings,
  Profile,
  Settings,
  SettingsChange,
  SystemPromptInfo,
  TemplateProblem,
} from "../types";
import type { CostTier } from "../utils/tokenCostGraph";
import type { Chapter, ChapterIndex } from "../utils/chapterSearch";
import { ownError, responseDetail } from "./responseDetail";

// A failed request's error, its message "<prefix>: <responseDetail>".
export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
  ) {
    super(message);
  }
}

async function responseError(response: Response, prefix: string): Promise<ApiError> {
  return new ApiError(`${prefix}: ${await responseDetail(response)}`, response.status);
}

// A backgrounded bash command that has not exited (server BackgroundJobInfo).
export interface BackgroundJob {
  job_id: string;
  command: string;
  tail: string;
  started_at: string;
}

export interface SkillDescriptor {
  name: string;
  description: string;
  activate: string;
  source_path?: string;
  shadowed_sources?: string[];
  unavailable?: boolean;
  origin?: string;
  mcp_server?: string;
  mcp_tool?: string;
  parameters?: ToolSchema;
}

// What the status-bar hook printed for a conversation (server StatusBar). All
// empty means show nothing.
export interface StatusBarItem {
  body?: string;
  bgcolor?: string;
  color?: string;
  title?: string;
  // Validated by the server; see HOOKS.md for the actions and their args.
  action?: string;
  args?: { commit?: string; url?: string };
}

export interface StatusBar {
  items?: StatusBarItem[];
  bgcolor?: string;
  color?: string;
  error?: string;
}

function mcpActivation(name: string): string {
  return `shelley mcp list '${name.replace(/'/g, "'\\''")}' -schema`;
}

function withMcpSelections(request: ChatRequest): ChatRequest {
  const tools = request.skills?.filter((name) => name.startsWith("mcp:")) ?? [];
  if (!tools.length) return request;
  const instructions = tools.map((name) => {
    const tool = name.slice(4);
    return `Use the MCP tool ${JSON.stringify(tool)} for this task. First read its documentation and input schema with \`${mcpActivation(tool)}\`, then call it with shelley mcp call and the appropriate arguments.`;
  });
  return {
    ...request,
    message: `${request.message}\n\n${instructions.join("\n")}`,
    skills: request.skills?.filter((name) => !name.startsWith("mcp:")),
  };
}

export interface AvailableModel {
  id: string;
  display_name?: string;
  source?: string;
  source_id?: string;
  mode?: string;
  base_url?: string;
  api_type?: string;
  api_model_name?: string;
  ready: boolean;
  max_context_tokens?: number;
  is_default?: boolean;
  supports_images?: boolean;
}

export interface OnboardingStatus {
  complete: boolean;
  has_ready_models: boolean;
  models: AvailableModel[];
}

export interface Workspace {
  id: string;
  slug: string;
  path: string;
  created_at: string;
  updated_at: string;
}

export interface AttachedIntegration {
  name: string;
  type: string;
  comment?: string;
  help?: string;
  team?: boolean;
  url: string;
  details?: {
    repositories?: { name: string; url: string; clone_command: string }[];
    model_counts?: {
      provider: string;
      mode?: string;
      chat?: number;
      embeddings?: number;
      transcription?: number;
      other?: number;
    }[];
    models_error?: string;
  };
}

export interface IntegrationsResponse {
  integrations: AttachedIntegration[];
}

export interface GitTourHeaderEntry {
  header: string;
}

export interface GitTourPatchEntry {
  patch: string;
  comment?: string;
  trivial?: boolean;
}

/** A screenshot or recording, stored in the repository as a git blob. */
export interface GitTourMediaEntry {
  blob: string;
  mime: string;
  name: string;
  comment?: string;
}

export type GitTourEntry = GitTourHeaderEntry | GitTourPatchEntry | GitTourMediaEntry;

/** A key design decision or a question for the reader. */
export interface GitTourItem {
  title: string;
  body?: string;
}

export interface GitTour {
  version: 1;
  title?: string;
  intro?: string;
  decisions?: GitTourItem[];
  questions?: GitTourItem[];
  chunks: GitTourEntry[];
}

export type GitTourBuildState = "absent" | "building" | "present" | "failed";

export interface GitTourBuildStatus {
  status: GitTourBuildState;
  hash: string;
  repository?: string;
  worker_conversation_id?: string;
  worker_slug?: string;
  error?: string;
}

export interface GitTourResponse {
  hash: string;
  tour: GitTour;
}

export interface ChatAcceptedResponse {
  status?: string;
  btw?: BtwReaderDescriptor;
  tour?: GitTourBuildStatus;
}

export interface BtwSummaryReceipt {
  status?: string;
  summary_id: string;
  btw: BtwReaderDescriptor;
}

class ApiService {
  private baseUrl = "/api";

  private postHeaders = {
    "Content-Type": "application/json",
  };

  async getConversationsSnapshot(): Promise<{
    conversations: ConversationWithState[];
    hash: string;
  }> {
    const response = await fetch(`${this.baseUrl}/conversations/snapshot`);
    if (!response.ok) {
      throw await responseError(response, "Failed to load conversations");
    }
    return response.json();
  }

  async acknowledgeConversationRead(
    conversationId: string,
    readAt: number,
  ): Promise<ConversationRead> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/read`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify({ read_at: readAt }),
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to mark conversation as read");
    }
    return response.json();
  }

  async markConversationUnread(conversationId: string): Promise<ConversationUnreadMark> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/unread`, {
      method: "POST",
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to mark conversation as unread");
    }
    return response.json();
  }

  async getModels(): Promise<AvailableModel[]> {
    const response = await fetch(`${this.baseUrl}/models`);
    if (!response.ok) {
      throw await responseError(response, "Failed to get models");
    }
    return response.json();
  }

  // The integrations requests bypass the HTTP cache: the browser holds a GET
  // behind a pending one for the same URL, for up to 20s, so a panel
  // reopened while reflection is slow to answer would wait out the old
  // request rather than ask again.
  async getIntegrations(): Promise<IntegrationsResponse> {
    const response = await fetch(`${this.baseUrl}/integrations`, { cache: "no-store" });
    if (!response.ok) {
      throw await responseError(response, "Failed to load integrations");
    }
    return response.json();
  }

  async getIntegrationDetails(name: string, team: boolean): Promise<AttachedIntegration> {
    const params = new URLSearchParams({ details: name, team: String(team) });
    const response = await fetch(`${this.baseUrl}/integrations?${params}`, { cache: "no-store" });
    if (!response.ok) {
      throw await responseError(response, "Failed to load integration details");
    }
    const body: IntegrationsResponse = await response.json();
    return body.integrations[0];
  }

  async sendTestNotification(message: string): Promise<void> {
    const response = await fetch(`${this.baseUrl}/integrations/notify/test`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify({ message }),
    });
    if (!response.ok) {
      throw await responseError(response, "Could not send test notification");
    }
  }

  async sendSlackTest(name: string, team: boolean, message: string): Promise<void> {
    const response = await fetch(`${this.baseUrl}/integrations/slack/test`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify({ name, team, message }),
    });
    if (!response.ok) {
      throw await responseError(response, "Could not send Slack test message");
    }
  }

  async refreshModels(): Promise<AvailableModel[]> {
    const response = await fetch(`${this.baseUrl}/models/refresh`, {
      method: "POST",
      headers: this.postHeaders,
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to refresh models");
    }
    return response.json();
  }

  async getOnboarding(): Promise<OnboardingStatus> {
    const response = await fetch(`${this.baseUrl}/onboarding`);
    if (!response.ok) {
      throw await responseError(response, "Failed to load onboarding");
    }
    return response.json();
  }

  async completeOnboarding(request: { openrouter_api_key: string }): Promise<OnboardingStatus> {
    const response = await fetch(`${this.baseUrl}/onboarding`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify(request),
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to configure providers");
    }
    return response.json();
  }

  async getWorkspaces(): Promise<Workspace[]> {
    const response = await fetch(`${this.baseUrl}/workspaces`);
    if (!response.ok) throw await responseError(response, "Failed to load workspaces");
    return response.json();
  }

  async getWorkspace(slug: string): Promise<Workspace> {
    const response = await fetch(`${this.baseUrl}/workspaces/${encodeURIComponent(slug)}`);
    if (!response.ok) throw await responseError(response, "Failed to load workspace");
    return response.json();
  }

  async ensureWorkspace(path: string, slug?: string): Promise<Workspace> {
    const response = await fetch(`${this.baseUrl}/workspaces`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify({ path, ...(slug ? { slug } : {}) }),
    });
    if (!response.ok) throw await responseError(response, "Failed to open workspace");
    return response.json();
  }

  async renameWorkspace(currentSlug: string, slug: string): Promise<Workspace> {
    const response = await fetch(`${this.baseUrl}/workspaces/${encodeURIComponent(currentSlug)}`, {
      method: "PATCH",
      headers: this.postHeaders,
      body: JSON.stringify({ slug }),
    });
    if (!response.ok) throw await responseError(response, "Failed to rename workspace");
    return response.json();
  }

  async getTools(): Promise<{
    tools: Array<{ name: string; summary: string; default_on: boolean }>;
  }> {
    const response = await fetch(`${this.baseUrl}/tools`);
    if (!response.ok) {
      throw await responseError(response, "Failed to get tools");
    }
    return response.json();
  }

  // Ask Shelley: seed a search chat with the ordinary results. Off (404)
  // unless the ask-shelley-search flag is on.
  async startSearchChat(
    query: string,
    signal: AbortSignal,
    matches: Array<
      Pick<Conversation, "conversation_id" | "slug"> & {
        search_snippet?: string;
        search_snippet_message_id?: string;
      }
    >,
  ): Promise<{ conversation: ConversationWithState }> {
    const response = await fetch(`${this.baseUrl}/conversations/search/enhance`, {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Shelley-Request": "1" },
      body: JSON.stringify({
        q: query,
        matches: matches.map((c) => ({
          conversation_id: c.conversation_id,
          slug: c.slug,
          snippet: c.search_snippet ?? "",
          message_id: c.search_snippet_message_id ?? "",
        })),
      }),
      signal,
    });
    if (!response.ok) throw await responseError(response, "Could not start search chat");
    return response.json();
  }

  // searchConversationsFTS performs a full-text search across both active AND
  // archived top-level conversations, using SQLite FTS5 over message bodies.
  // A conversation's chapters, oldest first, each anchored to the message it
  // starts at.
  async getConversationChapters(conversationId: string): Promise<Chapter[]> {
    const response = await fetch(
      `${this.baseUrl}/conversation/${encodeURIComponent(conversationId)}/themes`,
    );
    if (!response.ok) {
      throw await responseError(response, "Failed to load chapters");
    }
    return (await response.json()).chapters;
  }

  // The chapters of every top-level conversation that has any.
  async getConversationChapterIndex(): Promise<ChapterIndex> {
    const response = await fetch(`${this.baseUrl}/conversations/themes`);
    if (!response.ok) {
      throw await responseError(response, "Failed to load chapters");
    }
    return response.json();
  }

  async searchConversationsFTS(
    query: string,
    signal?: AbortSignal,
  ): Promise<ConversationWithState[]> {
    const params = new URLSearchParams({ q: query });
    const response = await fetch(`${this.baseUrl}/conversations/search?${params}`, { signal });
    if (!response.ok) {
      throw await responseError(response, "Failed to search conversations");
    }
    return response.json();
  }

  // createDraft creates a draft conversation server-side. Drafts hold the
  // unsent message text in a `draft` column and have no messages until the
  // user actually sends. They appear in the conversation list like any
  // other conversation, can be deleted, and get promoted (is_draft=false)
  // automatically when the first message is posted to them.
  async createDraft(request: {
    draft: string;
    model?: string;
    cwd?: string;
    conversation_options?: ChatRequest["conversation_options"];
  }): Promise<Conversation> {
    const response = await fetch(`${this.baseUrl}/conversations/draft`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify(request),
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to create draft");
    }
    return response.json();
  }

  // updateDraft partially updates a draft conversation in place: the draft
  // text (composer autosave), the model (composer picker), and/or the cwd
  // (command palette). Omitted fields keep their current value, so the
  // three update independently without clobbering each other. Returns 404
  // once the draft has been promoted (the model then travels with the chat
  // POST, and cwd is immutable thereafter); callers treat that as a no-op.
  async updateDraft(
    conversationId: string,
    fields: { draft?: string; model?: string; cwd?: string },
  ): Promise<Conversation> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/draft`, {
      method: "PUT",
      headers: this.postHeaders,
      body: JSON.stringify(fields),
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to update draft");
    }
    return response.json();
  }

  async sendMessageWithNewConversation(request: ChatRequest): Promise<{ conversation_id: string }> {
    const response = await fetch(`${this.baseUrl}/conversations/new`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify(withMcpSelections(request)),
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to start conversation");
    }
    return response.json();
  }

  async distillNewGeneration(
    sourceConversationId: string,
    model?: string,
    cwd?: string,
    method?: "default" | "compact",
    instructions?: string,
    keepFoundSecrets?: boolean,
  ): Promise<{ conversation_id: string; current_generation: number }> {
    const response = await fetch(`${this.baseUrl}/conversations/distill-new-generation`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify({
        source_conversation_id: sourceConversationId,
        model: model || "",
        cwd: cwd || "",
        method: method || "default",
        instructions: instructions || "",
        keep_found_secrets: keepFoundSecrets || undefined,
      }),
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to distill into new generation");
    }
    return response.json();
  }

  async startNewGeneration(conversationId: string): Promise<Conversation> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/new-generation`, {
      method: "POST",
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to start new generation");
    }
    return response.json();
  }

  async getConversationWithProgress(
    conversationId: string,
    onProgress?: (progress: {
      phase: "downloading" | "parsing";
      bytesDownloaded: number;
      bytesTotal?: number;
    }) => void,
    signal?: AbortSignal,
  ): Promise<StreamResponse> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}`, { signal });
    if (!response.ok) {
      throw await responseError(response, "Failed to get messages");
    }

    const contentLengthHeader = response.headers.get("Content-Length");
    const contentLength = contentLengthHeader ? Number(contentLengthHeader) : undefined;

    if (!response.body) {
      onProgress?.({
        phase: "parsing",
        bytesDownloaded: contentLength ?? 0,
        bytesTotal: contentLength,
      });
      return response.json();
    }

    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    const chunks: string[] = [];
    let bytesDownloaded = 0;
    const onAbort = () => {
      void reader.cancel().catch(() => {});
    };
    signal?.addEventListener("abort", onAbort, { once: true });

    try {
      while (true) {
        if (signal?.aborted) {
          throw signal.reason ?? new DOMException("The operation was aborted.", "AbortError");
        }
        const { done, value } = await reader.read();
        if (done) break;
        if (!value) continue;
        bytesDownloaded += value.byteLength;
        onProgress?.({
          phase: "downloading",
          bytesDownloaded,
          bytesTotal: contentLength,
        });
        chunks.push(decoder.decode(value, { stream: true }));
      }
    } finally {
      signal?.removeEventListener("abort", onAbort);
    }

    if (signal?.aborted) {
      throw signal.reason ?? new DOMException("The operation was aborted.", "AbortError");
    }

    chunks.push(decoder.decode());
    onProgress?.({
      phase: "parsing",
      bytesDownloaded,
      bytesTotal: contentLength,
    });

    try {
      return JSON.parse(chunks.join("")) as StreamResponse;
    } catch {
      throw new Error("Failed to parse conversation response");
    }
  }

  /**
   * Fetch only the messages after `sinceSequenceId`.
   *
   * Used when the local cache already holds a contiguous history and just
   * needs to re-check the tail (e.g. after a stream reconnect). Costs a few
   * hundred bytes instead of re-downloading a whole conversation, which for
   * a long one is megabytes of JSON.
   */
  async getConversationSince(
    conversationId: string,
    sinceSequenceId: number,
    signal?: AbortSignal,
  ): Promise<StreamResponse> {
    const response = await fetch(
      `${this.baseUrl}/conversation/${conversationId}?last_sequence_id=${sinceSequenceId}`,
      { signal },
    );
    if (!response.ok) {
      throw await responseError(response, `Failed to get messages since ${sinceSequenceId}`);
    }
    return response.json();
  }

  // Saves body in the server's upload directory; resolves to its absolute path.
  async uploadRaw(filename: string, body: Blob): Promise<string> {
    const response = await fetch(
      `${this.baseUrl}/upload/raw?filename=${encodeURIComponent(filename)}`,
      {
        method: "POST",
        headers: { "Content-Type": body.type || "application/octet-stream" },
        body,
      },
    );
    if (!response.ok) throw await responseError(response, `Failed to upload ${filename}`);
    const { path } = (await response.json()) as { path?: unknown };
    if (typeof path !== "string" || !path)
      throw new Error(`Upload of ${filename} returned no path`);
    return path;
  }

  async sendMessage(
    conversationId: string,
    request: ChatRequest,
    signal?: AbortSignal,
  ): Promise<ChatAcceptedResponse> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/chat`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify(withMcpSelections(request)),
      signal,
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to send message");
    }
    const body = await response.text();
    return body ? (JSON.parse(body) as ChatAcceptedResponse) : {};
  }

  async listBtwReaders(conversationId: string): Promise<BtwReaderDescriptor[]> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/btw`);
    if (!response.ok) throw await responseError(response, "Failed to load BTW readers");
    const data = (await response.json()) as { readers?: BtwReaderDescriptor[] };
    return data.readers ?? [];
  }

  async dismissBtwExchange(conversationId: string, exchangeId: string): Promise<void> {
    const response = await fetch(
      `${this.baseUrl}/conversation/${conversationId}/btw/${exchangeId}/dismiss`,
      { method: "POST", headers: this.postHeaders },
    );
    if (!response.ok) throw await responseError(response, "Failed to dismiss BTW");
  }

  async summarizeBtwExchange(
    conversationId: string,
    exchangeId: string,
  ): Promise<BtwSummaryReceipt> {
    const response = await fetch(
      `${this.baseUrl}/conversation/${conversationId}/btw/${exchangeId}/summarize`,
      { method: "POST", headers: this.postHeaders },
    );
    if (!response.ok) throw await responseError(response, "Failed to summarize BTW");
    return response.json();
  }

  // createStream opens the unified SSE stream. It delivers per-conversation
  // events (messages, conversation, conversation_state, tool_progress,
  // stream_delta, context_window_size) for ALL active conversations on a
  // single connection, plus server-wide events (conversation_list_patch,
  // notification_event, heartbeat). Each per-conversation event carries a
  // top-level conversation_id field for routing.
  createStream(opts: { conversationListHash?: string } = {}): EventSource {
    const params = new URLSearchParams();
    if (opts.conversationListHash) {
      params.set("conversation_list_hash", opts.conversationListHash);
    }
    const query = params.toString();
    return new EventSource(`${this.baseUrl}/stream2${query ? `?${query}` : ""}`);
  }

  // forkConversation creates a new conversation that copies all messages from
  // the source up to and including the given message (or sequence_id), and
  // returns the new conversation so the caller can navigate to it. With no
  // cutoff, the whole conversation is forked.
  async forkConversation(
    conversationId: string,
    opts: { messageId?: string; sequenceId?: number } = {},
  ): Promise<Conversation> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/fork`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify({
        message_id: opts.messageId,
        sequence_id: opts.sequenceId,
      }),
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to fork conversation");
    }
    return response.json();
  }

  async resumeConversation(conversationId: string): Promise<"resuming" | "not_applicable"> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/resume`, {
      method: "POST",
    });
    if (!response.ok) {
      throw await ownError(response, "Failed to resume conversation");
    }
    const body = (await response.json()) as { status?: string };
    return body.status === "resuming" ? "resuming" : "not_applicable";
  }

  async retryConversation(conversationId: string): Promise<void> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/retry`, {
      method: "POST",
    });
    if (!response.ok) {
      throw await ownError(response, "Failed to retry conversation");
    }
  }

  // Switch models and re-fire the request the previous model declined.
  async continueConversation(conversationId: string, model?: string): Promise<void> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/continue`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ model: model || "" }),
    });
    if (!response.ok) {
      throw await ownError(response, "Failed to continue conversation");
    }
  }

  async cancelConversation(
    conversationId: string,
  ): Promise<{ status: string; cancelled_subagents: number }> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/cancel`, {
      method: "POST",
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to cancel conversation");
    }
    try {
      const data = (await response.json()) as {
        status?: string;
        cancelled_subagents?: number;
      };
      return {
        status: data.status || "cancelled",
        cancelled_subagents: Number(data.cancelled_subagents) || 0,
      };
    } catch {
      return { status: "cancelled", cancelled_subagents: 0 };
    }
  }

  async cancelQueuedMessages(conversationId: string): Promise<void> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/cancel-queued`, {
      method: "POST",
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to cancel queued messages");
    }
  }

  async sendQueuedMessageNow(conversationId: string, queuedId: string): Promise<void> {
    const response = await fetch(
      `${this.baseUrl}/conversation/${conversationId}/send-queued?queued_id=${encodeURIComponent(queuedId)}`,
      { method: "POST" },
    );
    if (!response.ok) {
      throw await responseError(response, "Failed to send queued message now");
    }
  }

  // Cancel a single queued message by its QueuedMessage id.
  async cancelQueuedMessage(conversationId: string, queuedId: string): Promise<void> {
    const response = await fetch(
      `${this.baseUrl}/conversation/${conversationId}/cancel-queued?queued_id=${encodeURIComponent(queuedId)}`,
      { method: "POST" },
    );
    if (!response.ok) {
      throw await responseError(response, "Failed to cancel queued message");
    }
  }

  // Retry a failed durable queued item in place.
  async retryQueuedMessage(conversationId: string, queuedId: string): Promise<void> {
    const response = await fetch(
      `${this.baseUrl}/conversation/${conversationId}/retry-queued?queued_id=${encodeURIComponent(queuedId)}`,
      { method: "POST" },
    );
    if (!response.ok) {
      throw await responseError(response, "Failed to retry queued message");
    }
  }

  async validateCwd(path: string): Promise<{ valid: boolean; error?: string }> {
    const response = await fetch(`${this.baseUrl}/validate-cwd?path=${encodeURIComponent(path)}`);
    if (!response.ok) {
      throw await responseError(response, "Failed to validate cwd");
    }
    return response.json();
  }

  async listDirectory(path?: string): Promise<{
    path: string;
    parent: string;
    entries: Array<{ name: string; is_dir: boolean; git_head_subject?: string }>;
    git_head_subject?: string;
    /** Toplevel of the worktree containing `path` (if any). For a linked
     *  worktree, this is the worktree's own root, not the main repo. */
    git_repo_root?: string;
    /** Main repository root, set only when `git_repo_root` is a linked
     *  worktree (i.e. different from the main repo). */
    git_worktree_root?: string;
    error?: string;
  }> {
    const url = path
      ? `${this.baseUrl}/list-directory?path=${encodeURIComponent(path)}`
      : `${this.baseUrl}/list-directory`;
    const response = await fetch(url);
    if (!response.ok) {
      throw await responseError(response, "Failed to list directory");
    }
    return response.json();
  }

  async createDirectory(path: string): Promise<{ path?: string; error?: string }> {
    const response = await fetch(`${this.baseUrl}/create-directory`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify({ path }),
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to create directory");
    }
    return response.json();
  }

  async getArchivedConversations(): Promise<ConversationWithParticipants[]> {
    const response = await fetch(`${this.baseUrl}/conversations/archived`);
    if (!response.ok) {
      throw await responseError(response, "Failed to get archived conversations");
    }
    return response.json();
  }

  async archiveConversation(conversationId: string): Promise<Conversation> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/archive`, {
      method: "POST",
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to archive conversation");
    }
    return response.json();
  }

  async unarchiveConversation(conversationId: string): Promise<Conversation> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/unarchive`, {
      method: "POST",
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to unarchive conversation");
    }
    return response.json();
  }

  async deleteConversation(conversationId: string): Promise<void> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/delete`, {
      method: "POST",
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to delete conversation");
    }
  }

  async getConversationBySlug(slug: string): Promise<Conversation | null> {
    const response = await fetch(
      `${this.baseUrl}/conversation-by-slug/${encodeURIComponent(slug)}`,
    );
    if (response.status === 404) {
      return null;
    }
    if (!response.ok) {
      throw await responseError(response, "Failed to get conversation by slug");
    }
    return response.json();
  }

  // Git diff APIs
  async getGitDiffs(
    cwd: string,
    commit?: string,
    includeStats = true,
  ): Promise<{ diffs: GitDiffInfo[]; gitRoot: string }> {
    const params = new URLSearchParams({ cwd });
    if (commit) params.set("commit", commit);
    if (!includeStats) params.set("stats", "false");
    const response = await fetch(`${this.baseUrl}/git/diffs?${params}`);
    if (!response.ok) {
      throw new Error(await responseDetail(response));
    }
    return response.json();
  }

  async getGitTourStatus(cwd: string, hash: string): Promise<GitTourBuildStatus> {
    const params = new URLSearchParams({ cwd, hash });
    const response = await fetch(`${this.baseUrl}/git/tour/status?${params}`);
    if (!response.ok) {
      throw await responseError(response, "Failed to check commit tour status");
    }
    return response.json();
  }

  async requestGitTour(
    conversationId: string,
    cwd: string,
    hash: string,
  ): Promise<GitTourBuildStatus> {
    const accepted = await this.sendMessage(conversationId, {
      message: `/tour ${hash}\n${cwd}`,
    });
    if (!accepted.tour) throw new Error("Commit tour request returned no status");
    return accepted.tour;
  }

  gitTourMediaURL(cwd: string, blob: string): string {
    return `${this.baseUrl}/git/tour/media?${new URLSearchParams({ cwd, blob })}`;
  }

  async getGitTour(cwd: string, hash: string): Promise<GitTourResponse> {
    const params = new URLSearchParams({ cwd, hash });
    const response = await fetch(`${this.baseUrl}/git/tour?${params}`);
    if (!response.ok) {
      throw await responseError(response, "Failed to get commit tour");
    }
    return response.json();
  }

  // Null when the commit has no highlights, or they no longer match it.
  async getGitHighlights(cwd: string, hash: string): Promise<CommitHighlights | null> {
    const params = new URLSearchParams({ cwd, hash });
    const response = await fetch(`${this.baseUrl}/git/highlights?${params}`);
    if (response.status === 404) return null;
    if (!response.ok) {
      throw await responseError(response, "Failed to get commit highlights");
    }
    return (await response.json()).highlights;
  }

  async getGitGraph(
    cwd: string,
    limit = 500,
    scope: "all" | "current" = "all",
  ): Promise<import("../types").GitGraphResponse> {
    const response = await fetch(
      `${this.baseUrl}/git/graph?cwd=${encodeURIComponent(cwd)}&limit=${limit}&scope=${scope}`,
    );
    if (!response.ok) {
      throw new Error(await responseDetail(response));
    }
    return response.json();
  }

  async getGitCommitDetail(cwd: string, hash: string): Promise<import("../types").GitCommitDetail> {
    const response = await fetch(
      `${this.baseUrl}/git/commit-detail?cwd=${encodeURIComponent(cwd)}&hash=${encodeURIComponent(hash)}`,
    );
    if (!response.ok) {
      throw new Error(await responseDetail(response));
    }
    return response.json();
  }

  async getGitDiffFiles(diffId: string, cwd: string, to?: string): Promise<GitFileInfo[]> {
    const toParam = to ? `&to=${encodeURIComponent(to)}` : "";
    const response = await fetch(
      `${this.baseUrl}/git/diffs/${diffId}/files?cwd=${encodeURIComponent(cwd)}${toParam}`,
    );
    if (!response.ok) {
      throw await responseError(response, "Failed to get diff files");
    }
    return response.json();
  }

  // The file-diff endpoint for one file. `oldPath` names the left-hand file
  // when the commit renamed it; without it a renamed file comes back with
  // empty old content.
  gitFileDiffURL(
    diffId: string,
    filePath: string,
    cwd: string,
    to?: string,
    oldPath?: string,
  ): string {
    const params = new URLSearchParams({ cwd });
    if (to) params.set("to", to);
    if (oldPath) params.set("oldPath", oldPath);
    // Encode per segment so names containing '#', '?' or '%' survive the URL.
    const encodedPath = filePath.split("/").map(encodeURIComponent).join("/");
    return `${this.baseUrl}/git/file-diff/${diffId}/${encodedPath}?${params}`;
  }

  async getGitFileDiff(
    diffId: string,
    filePath: string,
    cwd: string,
    to?: string,
    oldPath?: string,
    asText = false,
  ): Promise<GitFileDiff> {
    const url = this.gitFileDiffURL(diffId, filePath, cwd, to, oldPath);
    const response = await fetch(url + (asText ? "&text=true" : ""));
    if (!response.ok) {
      throw await responseError(response, "Failed to get file diff");
    }
    return response.json();
  }

  async getGitCommitMessages(
    cwd: string,
    from: string,
    to?: string,
  ): Promise<{ hash: string; subject: string; body: string; author: string; isHead: boolean }[]> {
    const toParam = to ? `&to=${encodeURIComponent(to)}` : "";
    const response = await fetch(
      `${this.baseUrl}/git/commit-messages?cwd=${encodeURIComponent(cwd)}&from=${encodeURIComponent(from)}${toParam}`,
    );
    if (!response.ok) {
      throw await responseError(response, "Failed to get commit messages");
    }
    return response.json();
  }

  async amendGitMessage(cwd: string, message: string): Promise<void> {
    const response = await fetch(`${this.baseUrl}/git/amend-message`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify({ cwd, message }),
    });
    if (!response.ok) {
      throw new Error(`Failed to amend: ${await responseDetail(response)}`);
    }
  }

  async createGitWorktree(cwd: string): Promise<{ path?: string; error?: string }> {
    const response = await fetch(`${this.baseUrl}/git/create-worktree`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify({ cwd }),
    });
    if (!response.ok) {
      const data = await response.json().catch(() => ({}));
      throw new Error(data.error || `Failed to create worktree: ${response.statusText}`);
    }
    return response.json();
  }

  // The skills on disk for cwd (and the conversation), without MCP tools.
  async getSkillCatalog(
    cwd: string,
    conversationId: string | null,
    signal?: AbortSignal,
  ): Promise<{ skills: SkillDescriptor[] }> {
    const params = new URLSearchParams({ cwd });
    if (conversationId) params.set("conversation_id", conversationId);
    const response = await fetch(`${this.baseUrl}/skills?${params}`, { signal });
    if (!response.ok) throw await responseError(response, "Failed to load skills");
    return response.json();
  }

  async getSkills(
    cwd: string,
    conversationId: string | null,
    signal?: AbortSignal,
  ): Promise<{ skills: SkillDescriptor[]; warnings?: string[] }> {
    const catalog = await this.getSkillCatalog(cwd, conversationId, signal);
    let servers: McpServer[];
    try {
      servers = await mcpServersApi.list(signal);
    } catch (error) {
      signal?.throwIfAborted();
      return { ...catalog, warnings: [error instanceof Error ? error.message : String(error)] };
    }
    const tools = await Promise.allSettled(
      servers.map(async (server) => {
        const deadline = AbortSignal.timeout(5000);
        const toolSignal = signal ? AbortSignal.any([signal, deadline]) : deadline;
        const available = await mcpServersApi.tools(server.name, toolSignal);
        const valid = available.filter((tool) => /^[A-Za-z0-9_.-]{1,128}$/.test(tool.name));
        return {
          skills: valid.map((tool): SkillDescriptor => {
            const qualifiedName = `${server.name}.${tool.name}`;
            return {
              name: `mcp:${qualifiedName}`,
              mcp_server: server.name,
              mcp_tool: tool.name,
              description: tool.description || `Call ${qualifiedName}.`,
              activate: mcpActivation(qualifiedName),
              origin: "MCP tool",
              source_path: server.name,
              parameters: tool.inputSchema,
            };
          }),
          warnings:
            valid.length < available.length
              ? [`${server.name}: skipped tools with invalid names`]
              : [],
        };
      }),
    );
    signal?.throwIfAborted();
    return {
      skills: [
        ...catalog.skills,
        ...tools.flatMap((result) => (result.status === "fulfilled" ? result.value.skills : [])),
      ],
      warnings: tools.flatMap((result, index) =>
        result.status === "rejected"
          ? [
              `${servers[index].name}: ${result.reason instanceof Error ? result.reason.message : String(result.reason)}`,
            ]
          : result.value.warnings,
      ),
    };
  }

  // findFiles fuzzy-searches files under `dir` server-side. `query` is the
  // fuzzy pattern (empty returns the first files alphabetically); whitespace
  // splits it into terms that are ANDed, so "vm storage s3" matches
  // vm-storage-s3-design.md. A query that announces itself as a path (a
  // leading /, ~, ./ or ../) re-roots the search at the directory it names:
  // `search_dir` is then the directory matches are relative to, and
  // `match_query` the part of the query matched within it. Content search is
  // a second phase: pass `opts.content` "skip" for the fast name-only pass
  // (no snippets), then "only" for git-grep hits alone — each match then
  // carries `line`/`snippet`/`snippet_matched_indexes` and no path highlights
  // — so name matches render immediately while grep catches up. `signal` lets
  // callers abort superseded requests while the user types. `includeDirs` adds
  // folders to name results (is_dir=true, with a trailing slash in path);
  // file-only callers such as the editor's finder keep the existing default.
  async findFiles(
    dir: string,
    query: string,
    signal?: AbortSignal,
    opts?: { content?: "skip" | "only"; includeDirs?: boolean; limit?: number },
  ): Promise<{
    dir: string;
    search_dir: string;
    query: string;
    match_query: string;
    matches: Array<{
      path: string;
      is_dir?: boolean;
      matched_indexes?: number[];
      line?: number;
      snippet?: string;
      snippet_matched_indexes?: number[];
    }>;
    total: number;
    truncated: boolean;
  }> {
    const params = new URLSearchParams({ dir });
    if (query) params.set("q", query);
    if (opts?.content) params.set("content", opts.content);
    if (opts?.includeDirs) params.set("include_dirs", "true");
    if (opts?.limit) params.set("limit", String(opts.limit));
    const response = await fetch(`${this.baseUrl}/find-files?${params.toString()}`, { signal });
    if (!response.ok) {
      throw await responseError(response, "Failed to find files");
    }
    return response.json();
  }

  async readFile(path: string): Promise<{ path: string; content: string }> {
    const response = await fetch(`${this.baseUrl}/read-file?path=${encodeURIComponent(path)}`);
    if (!response.ok) {
      throw await responseError(response, "Failed to read file");
    }
    return response.json();
  }

  async writeFile(path: string, content: string): Promise<void> {
    const response = await fetch(`${this.baseUrl}/write-file`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify({ path, content }),
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to write file");
    }
  }

  async renameConversation(conversationId: string, slug: string): Promise<Conversation> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/rename`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify({ slug }),
    });
    if (!response.ok) {
      throw new Error(`Failed to rename conversation: ${await responseDetail(response)}`);
    }
    return response.json();
  }

  // A suggested new name, from the background model. Only while suggestions are on.
  async suggestConversationName(conversationId: string): Promise<string> {
    const response = await fetch(
      `${this.baseUrl}/conversation/${encodeURIComponent(conversationId)}/rename-suggestion`,
      { method: "POST", headers: this.postHeaders },
    );
    if (!response.ok) {
      throw await responseError(response, "Failed to suggest a name");
    }
    return (await response.json()).slug;
  }

  // Up to two suggested tags, from the background model. Only while suggestions
  // are on.
  async suggestConversationTags(
    conversationId: string,
    existingTags: string[],
    knownTags: string[],
    signal?: AbortSignal,
  ): Promise<string[]> {
    const response = await fetch(
      `${this.baseUrl}/conversation/${encodeURIComponent(conversationId)}/tag-suggestions`,
      {
        method: "POST",
        headers: this.postHeaders,
        body: JSON.stringify({ existing_tags: existingTags, known_tags: knownTags }),
        signal,
      },
    );
    if (!response.ok) {
      throw await responseError(response, "Failed to suggest tags");
    }
    return (await response.json()).tags;
  }

  // Applies tag additions and removals to the stored tags, so a change made
  // elsewhere meanwhile stays.
  async editConversationTags(
    conversationId: string,
    edits: { tag: string; add: boolean }[],
  ): Promise<Conversation> {
    const response = await fetch(
      `${this.baseUrl}/conversation/${encodeURIComponent(conversationId)}/tags`,
      { method: "POST", headers: this.postHeaders, body: JSON.stringify({ edits }) },
    );
    if (!response.ok) {
      throw await responseError(response, "Failed to update tags");
    }
    return response.json();
  }

  // Moves an existing conversation to a different working directory: the
  // user-driven counterpart of the agent's change_dir tool. The server
  // validates the path, updates the live toolset, and tells the agent, so this
  // is deliberately not a draft-style local update. Rejections are meaningful
  // (a missing directory, or a turn in flight), so the message is surfaced.
  async setConversationCwd(conversationId: string, cwd: string): Promise<Conversation> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/cwd`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify({ cwd }),
    });
    if (!response.ok) {
      throw new Error(`Failed to change directory: ${await responseDetail(response)}`);
    }
    return response.json();
  }

  // Moves an idle conversation, with its subagents, to a directory on an SSH
  // host, or back to this host (host ""; dir "" is the one it had here). The
  // server checks the host and directory first and says why it refuses.
  async moveConversation(
    conversationId: string,
    host: string,
    dir: string,
  ): Promise<{ conversation: Conversation; ssh_host: string }> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/machine`, {
      method: "PUT",
      headers: this.postHeaders,
      body: JSON.stringify({ host, dir }),
    });
    if (!response.ok) {
      throw new Error(`Could not move the conversation: ${await responseDetail(response)}`);
    }
    return response.json();
  }

  // Turns the compact_in_place tool on in a conversation started without it
  // (the Compact in Place button). Refused mid-turn; the message says so.
  async enableCompactInPlace(conversationId: string): Promise<Conversation> {
    const response = await fetch(
      `${this.baseUrl}/conversation/${conversationId}/enable-compact-in-place`,
      { method: "POST", headers: this.postHeaders },
    );
    if (!response.ok) {
      throw new Error(`Failed to enable compacting in place: ${await responseDetail(response)}`);
    }
    return response.json();
  }

  // Changes an existing conversation's settings (see SettingsChange). The
  // server records a marker and broadcasts the updated conversation.
  async updateConversationSettings(
    conversationId: string,
    change: SettingsChange,
  ): Promise<ConversationSettings> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/settings`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify(change),
    });
    if (!response.ok) throw await responseError(response, "Failed to change settings");
    return response.json();
  }

  async updateConversationTags(conversationId: string, tags: string[]): Promise<Conversation> {
    const response = await fetch(`${this.baseUrl}/conversation/${conversationId}/tags`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify({ tags }),
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to update tags");
    }
    return response.json();
  }

  async getBackgroundJobs(conversationId: string): Promise<BackgroundJob[]> {
    const response = await fetch(
      `${this.baseUrl}/conversation/${encodeURIComponent(conversationId)}/background-jobs`,
    );
    if (!response.ok) {
      throw await responseError(response, "Failed to get background jobs");
    }
    return response.json();
  }

  async killBackgroundJob(conversationId: string, jobId: string): Promise<void> {
    const response = await fetch(
      `${this.baseUrl}/conversation/${encodeURIComponent(conversationId)}/background-jobs/${encodeURIComponent(jobId)}/kill`,
      { method: "POST" },
    );
    if (!response.ok) {
      throw await responseError(response, "Failed to kill background job");
    }
  }

  async getStatusBar(conversationId: string, signal?: AbortSignal): Promise<StatusBar> {
    const response = await fetch(
      `${this.baseUrl}/conversation/${encodeURIComponent(conversationId)}/status-bar`,
      { signal },
    );
    if (!response.ok) {
      throw await responseError(response, "Failed to get status bar");
    }
    return response.json();
  }

  // Version check APIs
  async checkVersion(forceRefresh = false): Promise<VersionInfo> {
    const url = forceRefresh ? "/version-check?refresh=true" : "/version-check";
    const response = await fetch(url);
    if (!response.ok) {
      throw await responseError(response, "Failed to check version");
    }
    return response.json();
  }

  async getChangelog(currentTag: string, latestTag: string): Promise<CommitInfo[]> {
    const params = new URLSearchParams({ current: currentTag, latest: latestTag });
    const response = await fetch(`/version-changelog?${params}`);
    if (!response.ok) {
      throw await responseError(response, "Failed to get changelog");
    }
    return response.json();
  }

  async upgrade(restart: boolean = false): Promise<{ status: string; message: string }> {
    const url = restart ? "/upgrade?restart=true" : "/upgrade";
    const response = await fetch(url, {
      method: "POST",
      headers: { "X-Shelley-Request": "1" },
    });
    if (!response.ok) {
      throw new ApiError(await responseDetail(response), response.status);
    }
    return response.json();
  }

  async getVersion(): Promise<{ tag?: string }> {
    // A hard deadline, kept through the body. AbortSignal.timeout() isn't
    // available in every browser we support.
    const ctl = new AbortController();
    const timer = setTimeout(() => ctl.abort(), 5000);
    try {
      const response = await fetch("/version", { signal: ctl.signal });
      if (!response.ok) {
        throw await responseError(response, "Failed to get version");
      }
      return await response.json();
    } finally {
      clearTimeout(timer);
    }
  }

  async upgradeHeadlessShell(): Promise<{ status: string; message: string; version: string }> {
    const response = await fetch("/upgrade-headless-shell", {
      method: "POST",
      headers: { "X-Shelley-Request": "1" },
    });
    if (!response.ok) {
      throw new Error(await responseDetail(response));
    }
    return response.json();
  }

  async exit(): Promise<{ status: string; message: string }> {
    const response = await fetch("/exit", {
      method: "POST",
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to exit");
    }
    return response.json();
  }

  // Today's estimated model spend against the daily limit.
  async getDailySpend(): Promise<DailySpendStatus> {
    const response = await fetch(`${this.baseUrl}/daily-spend`);
    if (!response.ok) {
      throw await responseError(response, "Failed to get the daily spend");
    }
    return response.json();
  }

  // The background_model setting and what automatic picks for `model`.
  async getBackgroundModel(model?: string): Promise<BackgroundModelInfo> {
    const query = model ? `?model=${encodeURIComponent(model)}` : "";
    const response = await fetch(`${this.baseUrl}/background-model${query}`);
    if (!response.ok) {
      throw await responseError(response, "Failed to get the background model");
    }
    return response.json();
  }

  async getSettings(): Promise<Record<string, string>> {
    const response = await fetch("/settings");
    if (!response.ok) {
      throw await responseError(response, "Failed to get settings");
    }
    return response.json();
  }

  async setSetting(key: string, value: string): Promise<{ status: string }> {
    const response = await fetch("/settings", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-Shelley-Request": "1",
      },
      body: JSON.stringify({ key, value }),
    });
    if (!response.ok) {
      throw new Error(await responseDetail(response));
    }
    return response.json();
  }

  async dismissResourceNotice(kind: ResourceKind, episodeId: number): Promise<ResourceStatus> {
    const response = await fetch(`/api/resources/${kind}/dismiss`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-Shelley-Request": "1",
      },
      body: JSON.stringify({ episode_id: episodeId }),
    });
    if (!response.ok) {
      throw new Error(await responseDetail(response));
    }
    return response.json();
  }

  async dismissHookHealth(episodeId: number): Promise<HookHealthStatus> {
    const response = await fetch(`/api/hooks/end-of-turn/dismiss`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-Shelley-Request": "1",
      },
      body: JSON.stringify({ episode_id: episodeId }),
    });
    if (!response.ok) {
      throw new Error(await responseDetail(response));
    }
    return response.json();
  }
}

export const api = new ApiService();

// Feature flags API. Flags are declared in Go (package featureflags); the
// server returns the merged registry+override list. `override === undefined`
// means "no override stored"; deleting an override reverts to `default`.
export interface FeatureFlag {
  name: string;
  description: string;
  default: unknown;
  override?: unknown;
}

export const featureFlagsApi = {
  async list(): Promise<FeatureFlag[]> {
    const r = await fetch("/feature-flags");
    if (!r.ok) throw await responseError(r, "Failed to load feature flags");
    return r.json();
  },
  async set(name: string, value: unknown): Promise<void> {
    const r = await fetch("/feature-flags", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Shelley-Request": "1" },
      body: JSON.stringify({ name, value }),
    });
    if (!r.ok) throw new Error(await responseDetail(r));
  },
  async clear(name: string): Promise<void> {
    const r = await fetch("/feature-flags", {
      method: "DELETE",
      headers: { "Content-Type": "application/json", "X-Shelley-Request": "1" },
      body: JSON.stringify({ name }),
    });
    if (!r.ok) throw new Error(await responseDetail(r));
  },
};

// A stored secret, without its value (server Secret, server/secrets.go).
export interface Secret {
  id: string;
  kind: string;
  conversation_id: string | null;
  conversation_slug: string | null;
  expires_at: string;
}

/** A span of a draft the chat API would take out as a secret, in UTF-16
 *  code units (server SecretSpan). */
export interface SecretSpan {
  start: number;
  end: number;
  kind: string;
  label: string;
  /** The user's own {{secret=...}} mark, and a value stored already:
   *  keep_found_secrets keeps neither. */
  manual?: boolean;
  stored?: boolean;
}

async function secretsRequest(
  method: string,
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<Response> {
  const r = await fetch(`/api/secrets${path}`, {
    method,
    headers: { "Content-Type": "application/json", "X-Shelley-Request": "1" },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal,
  });
  if (!r.ok) throw new Error(await responseDetail(r));
  return r;
}

export const secretsApi = {
  async list(): Promise<Secret[]> {
    return (await secretsRequest("GET", "")).json();
  },
  async detect(text: string, signal?: AbortSignal): Promise<SecretSpan[]> {
    return (await secretsRequest("POST", "/detect", { text }, signal)).json();
  },
  async remove(id: string): Promise<void> {
    await secretsRequest("DELETE", `/${encodeURIComponent(id)}`);
  },
  async reveal(id: string): Promise<string> {
    return (
      (await (await secretsRequest("POST", `/${encodeURIComponent(id)}/reveal`)).json()) as {
        value: string;
      }
    ).value;
  },
};

// The favicon emoji comes from exe.dev when the VM has one; otherwise it is
// Shelley's own stored emoji, which set() changes. href is the favicon data URI.
export interface FaviconEmoji {
  emoji: string;
  source: "exe.dev" | "shelley";
  href: string;
}

export const faviconEmojiApi = {
  async get(): Promise<FaviconEmoji> {
    const r = await fetch("/api/favicon-emoji");
    if (!r.ok) throw await responseError(r, "Failed to load favicon emoji");
    return r.json();
  },
  async set(emoji: string): Promise<FaviconEmoji> {
    const r = await fetch("/api/favicon-emoji", {
      method: "PUT",
      headers: { "Content-Type": "application/json", "X-Shelley-Request": "1" },
      body: JSON.stringify({ emoji }),
    });
    if (!r.ok) throw await responseError(r, "Failed to save favicon emoji");
    return r.json();
  },
};

// models.dev pricing, USD per million tokens. null = model known but unpriced.
// Mirrors ModelCost in utils/tokenCostGraph; stays structurally compatible so
// the fetched costs feed the cost-graph math directly.
export interface ModelCostDTO {
  input: number;
  output: number;
  cache_read: number;
  cache_write: number;
  // Context-size pricing cliffs (ascending by context); absent for flat
  // pricing. See effectiveCost in utils/tokenCostGraph.
  tiers?: CostTier[];
}

// Module-level cache so reopening the context popup doesn't refetch.
// Models whose fetch failed stay uncached and are retried next call.
const modelCostCache = new Map<string, ModelCostDTO | null>();

export const modelCostsApi = {
  async lookup(
    models: { model: string; url: string }[],
  ): Promise<Record<string, ModelCostDTO | null>> {
    const missing = models.filter((m) => !modelCostCache.has(m.model));
    if (missing.length > 0) {
      const r = await fetch("/api/model-costs", {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Shelley-Request": "1" },
        body: JSON.stringify({ models: missing }),
      });
      if (!r.ok) throw await responseError(r, "Failed to load model costs");
      const data = (await r.json()) as { costs: Record<string, ModelCostDTO | null> };
      for (const m of missing) modelCostCache.set(m.model, data.costs[m.model] ?? null);
    }
    const out: Record<string, ModelCostDTO | null> = {};
    for (const m of models) out[m.model] = modelCostCache.get(m.model) ?? null;
    return out;
  },
};

// Descendant direct and indirect usage grouped by (model, endpoint).
// One (model, endpoint, effective-rate) aggregate of subagent usage. A model
// whose calls crossed a context-size pricing tier yields more than one row —
// one per rate — each carrying that tier's flat rates in `cost` (no nested
// tiers). The UI regroups rows by model and shows "mixed rates" where they
// differ; estimated_usd is already tier-accurate.
export interface SubagentModelUsageDTO {
  model: string;
  url: string;
  llm_calls: number;
  input_tokens: number;
  cache_creation_input_tokens: number;
  cache_read_input_tokens: number;
  output_tokens: number;
  estimated_usd: number;
  reported_usd: number;
  cost: ModelCostDTO | null;
}

// Aggregated LLM usage across a conversation's subagents (recursive).
export interface SubagentUsageDTO {
  per_model: SubagentModelUsageDTO[];
  llm_calls: number;
  estimated_usd: number;
  reported_usd: number;
  unpriced_reported_usd: number;
  unpriced_models: string[];
  unpriced_calls: number;
}

export const subagentUsageApi = {
  async get(conversationId: string, signal?: AbortSignal): Promise<SubagentUsageDTO> {
    const r = await fetch(`/api/conversation/${conversationId}/subagent-usage`, {
      headers: { "X-Shelley-Request": "1" },
      signal,
    });
    if (!r.ok) throw await responseError(r, "Failed to load subagent usage");
    return (await r.json()) as SubagentUsageDTO;
  },
};

// The split of the last model request's prompt (see server/context_parts.go).
export interface ContextPartsDTO {
  total: number;
  parts: { label: string; tokens: number }[];
}

export const contextPartsApi = {
  async get(conversationId: string, signal?: AbortSignal): Promise<ContextPartsDTO> {
    const r = await fetch(`/api/conversation/${conversationId}/context-parts`, {
      headers: { "X-Shelley-Request": "1" },
      signal,
    });
    if (!r.ok) throw await responseError(r, "Failed to load what fills the context");
    return (await r.json()) as ContextPartsDTO;
  },
};

// Custom models API
export type ModelProviderType =
  "anthropic" | "openai" | "openai-responses" | "gemini" | "gemini-interactions";

export interface CustomModel {
  model_id: string;
  display_name: string;
  provider_type: ModelProviderType;
  endpoint: string;
  has_api_key: boolean;
  model_name: string;
  max_tokens: number;
  published_max_tokens?: number;
  effective_max_tokens?: number;
  reasoning_effort: string; // Legacy provider-verbatim default
  reasoning_replay: "auto" | "none" | "reasoning_content";
  resolved_reasoning_replay?: "none" | "reasoning_content";
  reasoning_support: "auto" | "yes" | "no";
  reasoning_map: string;
  supports_reasoning: boolean;
  image_support: "auto" | "yes" | "no";
  supports_images: boolean; // Resolved boolean that image_support evaluates to
}

export interface BackgroundModelInfo {
  model: string; // "" means automatic
  model_display_name?: string;
  automatic: string;
  automatic_display_name: string;
}

export interface CreateCustomModelRequest {
  display_name: string;
  provider_type: ModelProviderType;
  endpoint: string;
  api_key: string;
  model_name: string;
  max_tokens: number;
  reasoning_effort: string; // Legacy provider-verbatim default
  reasoning_replay: "auto" | "none" | "reasoning_content";
  reasoning_support: "auto" | "yes" | "no";
  reasoning_map: string;
  image_support: "auto" | "yes" | "no";
}

export interface TestCustomModelRequest {
  model_id?: string; // If provided with empty api_key, use stored key
  provider_type: ModelProviderType;
  endpoint: string;
  api_key: string;
  model_name: string;
  max_tokens?: number;
  reasoning_effort?: string;
  reasoning_replay?: "auto" | "none" | "reasoning_content";
  reasoning_support?: "auto" | "yes" | "no";
  reasoning_map?: string;
}

class CustomModelsApi {
  private baseUrl = "/api";

  private postHeaders = {
    "Content-Type": "application/json",
  };

  async getCustomModels(): Promise<CustomModel[]> {
    const response = await fetch(`${this.baseUrl}/custom-models`);
    if (!response.ok) {
      throw await responseError(response, "Failed to get custom models");
    }
    return response.json();
  }

  async createCustomModel(request: CreateCustomModelRequest): Promise<CustomModel> {
    const response = await fetch(`${this.baseUrl}/custom-models`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify(request),
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to create custom model");
    }
    return response.json();
  }

  async updateCustomModel(
    modelId: string,
    request: Partial<CreateCustomModelRequest>,
  ): Promise<CustomModel> {
    const response = await fetch(`${this.baseUrl}/custom-models/${modelId}`, {
      method: "PUT",
      headers: this.postHeaders,
      body: JSON.stringify(request),
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to update custom model");
    }
    return response.json();
  }

  async deleteCustomModel(modelId: string): Promise<void> {
    const response = await fetch(`${this.baseUrl}/custom-models/${modelId}`, {
      method: "DELETE",
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to delete custom model");
    }
  }

  async duplicateCustomModel(modelId: string, displayName?: string): Promise<CustomModel> {
    const response = await fetch(`${this.baseUrl}/custom-models/${modelId}/duplicate`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify({ display_name: displayName }),
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to duplicate custom model");
    }
    return response.json();
  }

  async testCustomModel(
    request: TestCustomModelRequest,
  ): Promise<{ success: boolean; message: string }> {
    const response = await fetch(`${this.baseUrl}/custom-models-test`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify(request),
    });
    if (!response.ok) {
      throw await responseError(response, "Failed to test custom model");
    }
    return response.json();
  }
}

export const customModelsApi = new CustomModelsApi();

export interface ModelProviderInput {
  provider_type: ModelProviderType;
  endpoint: string;
  api_key: string;
  display_name: string;
}

export interface ModelProviderConnection {
  provider_id: string;
  provider_type: ModelProviderType;
  endpoint: string;
  display_name: string;
  has_api_key: boolean;
  model_count: number;
}

export const modelProvidersApi = {
  async check(input: ModelProviderInput, id?: string): Promise<{ id: string; name?: string }[]> {
    const path = id
      ? `/api/model-providers/${encodeURIComponent(id)}/check`
      : "/api/model-providers/check";
    const response = await fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(input),
    });
    if (!response.ok) throw await responseError(response, "Failed to check models");
    return response.json();
  },

  async list(): Promise<ModelProviderConnection[]> {
    const response = await fetch("/api/model-providers");
    if (!response.ok) throw await responseError(response, "Failed to load providers");
    return response.json();
  },

  async create(input: ModelProviderInput): Promise<ModelProviderConnection> {
    const response = await fetch("/api/model-providers", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(input),
    });
    if (!response.ok) throw await responseError(response, "Failed to add provider");
    return response.json();
  },

  async update(id: string, input: ModelProviderInput): Promise<ModelProviderConnection> {
    const response = await fetch(`/api/model-providers/${encodeURIComponent(id)}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(input),
    });
    if (!response.ok) throw await responseError(response, "Failed to update provider");
    return response.json();
  },

  async refresh(id: string): Promise<ModelProviderConnection> {
    const response = await fetch(`/api/model-providers/${encodeURIComponent(id)}/refresh`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
    });
    if (!response.ok) throw await responseError(response, "Failed to refresh provider");
    return response.json();
  },

  async remove(id: string): Promise<void> {
    const response = await fetch(`/api/model-providers/${encodeURIComponent(id)}`, {
      method: "DELETE",
    });
    if (!response.ok) throw await responseError(response, "Failed to remove provider");
  },
};

export interface McpServer {
  name: string;
  url: string;
  description: string;
  headers: Record<string, string>;
  auth?: "" | "logged_in" | "login_required";
  login_url?: string;
  /** Connection or sign-in state; see utils/mcpStatus.ts. */
  status?: McpStatus;
  status_message?: string;
  integration?: string;
}

export type McpStatus =
  | ""
  | "connected"
  | "failed"
  | "signing_in"
  | "signed_in"
  | "sign_in_failed"
  | "sign_in_required"
  | "signed_out";

// The parts of a tool's input JSON Schema that ToolDescriptionCard shows.
export interface ToolSchema {
  properties?: Record<string, { type?: string | string[]; description?: string; enum?: unknown[] }>;
  required?: string[];
}

export interface McpTool {
  name: string;
  description?: string;
  inputSchema: ToolSchema;
}

async function mcpFetch(path: string, failure: string, init?: RequestInit): Promise<Response> {
  const response = await fetch(`/api/mcp/servers${path}`, init);
  if (!response.ok) throw await responseError(response, failure);
  return response;
}

const mcpPath = (name: string) => `/${encodeURIComponent(name)}`;

export const mcpServersApi = {
  async list(signal?: AbortSignal): Promise<McpServer[]> {
    return (await mcpFetch("", "Failed to load MCP servers", { signal })).json();
  },
  async save(server: McpServer, isNew: boolean): Promise<void> {
    await mcpFetch(isNew ? "" : mcpPath(server.name), "Failed to save MCP server", {
      method: isNew ? "POST" : "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(server),
    });
  },
  async remove(name: string): Promise<void> {
    await mcpFetch(mcpPath(name), "Failed to delete MCP server", { method: "DELETE" });
  },
  async logout(name: string): Promise<void> {
    await mcpFetch(`${mcpPath(name)}/logout`, "Failed to log out", { method: "POST" });
  },
  async tools(name: string, signal?: AbortSignal): Promise<McpTool[]> {
    const response = await mcpFetch(`${mcpPath(name)}/tools`, "Failed to list tools", { signal });
    return ((await response.json()) as { tools: McpTool[] }).tools;
  },
};

async function profilesFetch(path: string, failure: string, init?: RequestInit) {
  const response = await fetch(`/api${path}`, init);
  if (!response.ok) throw await responseError(response, failure);
  return response;
}

export const profilesApi = {
  async list(): Promise<Profile[]> {
    return (await profilesFetch("/profiles", "Failed to load profiles")).json();
  },
  async create(name: string, settings: Settings): Promise<Profile> {
    const response = await profilesFetch("/profiles", "Failed to save profile", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name, ...settings }),
    });
    return response.json();
  },
  async update(name: string, settings: Settings): Promise<Profile> {
    const response = await profilesFetch(
      `/profiles/${encodeURIComponent(name)}`,
      "Failed to save profile",
      {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(settings),
      },
    );
    return response.json();
  },
  async makeDefault(name: string): Promise<Profile> {
    const response = await profilesFetch(
      `/profiles/${encodeURIComponent(name)}/default`,
      "Failed to change the default profile",
      { method: "POST" },
    );
    return response.json();
  },
  async restore(name: string): Promise<Profile> {
    const response = await profilesFetch(
      `/profiles/${encodeURIComponent(name)}/restore`,
      "Failed to restore profile defaults",
      { method: "POST" },
    );
    return response.json();
  },
  async remove(name: string): Promise<void> {
    await profilesFetch(`/profiles/${encodeURIComponent(name)}`, "Failed to delete profile", {
      method: "DELETE",
    });
  },
  async systemPrompt(): Promise<SystemPromptInfo> {
    return (await profilesFetch("/system-prompt", "Failed to load the system prompt")).json();
  },
  /** Why template can't be rendered, or null if it can. */
  async checkSystemPrompt(template: string, signal: AbortSignal): Promise<TemplateProblem | null> {
    const response = await profilesFetch("/system-prompt/check", "Failed to check the template", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ template }),
      signal,
    });
    return ((await response.json()) as { error: TemplateProblem | null }).error;
  },
};

// Notification channels API
export interface NotificationChannelAPI {
  channel_id: string;
  channel_type: string;
  display_name: string;
  enabled: boolean;
  config: Record<string, string>;
  configured_secrets: string[];
}

export interface CreateNotificationChannelRequest {
  channel_type: string;
  display_name: string;
  enabled: boolean;
  config: Record<string, string>;
}

export interface UpdateNotificationChannelRequest {
  display_name: string;
  enabled: boolean;
  config: Record<string, string>;
}

export interface ChannelTypeInfo {
  type: string;
  label: string;
  config_fields: {
    name: string;
    label: string;
    type: string;
    required: boolean;
    placeholder?: string;
    default?: string;
    description?: string;
    options?: string[];
  }[];
}

class NotificationChannelsApi {
  private baseUrl = "/api";

  private postHeaders = {
    "Content-Type": "application/json",
  };

  private async throwIfNotOk(response: Response, fallback: string): Promise<void> {
    if (response.ok) return;
    throw new Error(`${fallback}: ${await responseDetail(response)}`);
  }

  async getChannels(): Promise<NotificationChannelAPI[]> {
    const response = await fetch(`${this.baseUrl}/notification-channels`);
    await this.throwIfNotOk(response, "Failed to get notification channels");
    return response.json();
  }

  async createChannel(request: CreateNotificationChannelRequest): Promise<NotificationChannelAPI> {
    const response = await fetch(`${this.baseUrl}/notification-channels`, {
      method: "POST",
      headers: this.postHeaders,
      body: JSON.stringify(request),
    });
    await this.throwIfNotOk(response, "Failed to create notification channel");
    return response.json();
  }

  async updateChannel(
    channelId: string,
    request: UpdateNotificationChannelRequest,
  ): Promise<NotificationChannelAPI> {
    const response = await fetch(`${this.baseUrl}/notification-channels/${channelId}`, {
      method: "PUT",
      headers: this.postHeaders,
      body: JSON.stringify(request),
    });
    await this.throwIfNotOk(response, "Failed to update notification channel");
    return response.json();
  }

  async deleteChannel(channelId: string): Promise<void> {
    const response = await fetch(`${this.baseUrl}/notification-channels/${channelId}`, {
      method: "DELETE",
    });
    await this.throwIfNotOk(response, "Failed to delete notification channel");
  }

  async testChannel(channelId: string): Promise<{ success: boolean; message: string }> {
    const response = await fetch(`${this.baseUrl}/notification-channels/${channelId}/test`, {
      method: "POST",
      headers: this.postHeaders,
    });
    await this.throwIfNotOk(response, "Failed to test notification channel");
    return response.json();
  }
}

export const notificationChannelsApi = new NotificationChannelsApi();
