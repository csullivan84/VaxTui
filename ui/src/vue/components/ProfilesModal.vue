<!-- Profiles: named settings a conversation starts from or switches to. The
     list says what each sets and switches to one, makes one the default, or
     deletes one; the editor sets everything a profile holds: model and
     reasoning, tools, and system prompt. Saving the settings in effect into
     a profile happens in the model picker, where they're changed. -->
<template>
  <Modal :is-open="isOpen" :title="title" class-name="modal-wide" @close="emit('close')">
    <!-- Editor -->
    <div v-if="draft" ref="editorRef" class="profiles-editor">
      <section v-if="draft.isNew" class="profiles-section">
        <label class="advanced-settings-header" for="profiles-name">Name</label>
        <input id="profiles-name" v-model="draft.name" class="profiles-name" autocomplete="off" />
      </section>
      <section class="profiles-section">
        <h3 class="advanced-settings-header profiles-section-title">Model</h3>
        <div class="profiles-model">
          <ModelPicker
            :models="models"
            :selected-model="draft.settings.model || defaultModel"
            :thinking-level="(draft.settings.thinking_level || 'default') as ThinkingLevel"
            :show-recent="false"
            :catalog-actions="false"
            append-to-body
            aria-label-prefix="Profile model"
            @select-model="setModel"
            @select-combination="setModel"
            @thinking-change="setThinking"
          />
          <span v-if="!draft.settings.model" class="profiles-hint">
            {{ defaultModelLabel ? `Server default (${defaultModelLabel})` : "Server default" }}
          </span>
          <Button
            v-else-if="defaultModel"
            size="small"
            text
            :label="`Use server default (${defaultModelLabel})`"
            @click="setModel('')"
          />
        </div>
      </section>
      <section class="profiles-section">
        <ToolSettings
          v-model:overrides="draft.settings.tool_overrides"
          v-model:nudge="draft.settings.compact_nudge_tokens"
          :tools="tools"
        />
      </section>
      <!-- Keep-warm spends money on a timer, so it ships off and says what
           it costs where it is turned on. -->
      <section class="profiles-section">
        <h3 class="advanced-settings-header profiles-section-title">Prompt cache</h3>
        <label class="profiles-field-label" :for="keepWarmId">
          Keep the prompt cache warm for (minutes, 0 is off)
        </label>
        <input
          :id="keepWarmId"
          class="profiles-number"
          type="number"
          inputmode="numeric"
          min="0"
          max="240"
          step="5"
          data-testid="profile-keep-warm"
          :aria-describedby="keepWarmHintId"
          :value="draft.settings.cache_keep_warm_minutes"
          @change="setKeepWarm(($event.target as HTMLInputElement).value)"
        />
        <p :id="keepWarmHintId" class="profiles-hint">
          Off by default. Costs money: after each reply, VaxTui sends the conversation again
          shortly before the provider's cache expires (about every 4 minutes for Claude) until this
          many minutes have passed. Each refresh is a paid request, billed as a cache read of the
          whole conversation; coming back within the window then avoids paying to write the cache
          again. Starts after the next reply.
        </p>
      </section>
      <section class="profiles-section">
        <h3 class="advanced-settings-header profiles-section-title">System prompt</h3>
        <SystemPromptEditor
          v-model="draft.settings.system_prompt"
          @problem="promptProblem = $event"
        />
      </section>
    </div>

    <!-- List -->
    <template v-else>
      <div v-if="error" class="profiles-error" role="alert">{{ error }}</div>
      <!-- Each action names its profile, so a screen reader's list of
           buttons tells them apart. Focus moves into a confirmation and back
           out of it, and to what remains after an action that takes its
           button away. -->
      <ul ref="listRef" class="profiles-list">
        <li
          v-for="p in profiles"
          :key="p.name"
          class="profiles-item"
          data-testid="profile-row"
          :data-profile="p.name"
        >
          <div class="profiles-item-head">
            <span class="profiles-item-name">{{ p.name }}</span>
            <span v-if="p.builtin" class="profiles-badge">
              {{ p.user_edited ? "customized built-in" : "built-in" }}
            </span>
            <span v-if="p.default" class="profiles-badge">default</span>
            <span v-if="p.name === current" class="profiles-badge profiles-badge-current">
              in use
            </span>
          </div>
          <div class="profiles-item-summary">{{ summarize(p) }}</div>
          <template v-if="pending?.name === p.name">
            <p v-if="pending.action === 'restore'" :id="confirmHintId" class="profiles-hint">
              Replace this profile's settings with the built-in defaults? Conversations that haven't
              changed their own settings take them at their next turn.
            </p>
            <div class="profiles-item-actions profiles-item-confirm">
              <Button
                size="small"
                severity="danger"
                :label="`${pending.action === 'restore' ? 'Restore' : 'Delete'} “${p.name}”`"
                v-aria-disabled="busy"
                data-action="confirm"
                :aria-describedby="pending.action === 'restore' ? confirmHintId : undefined"
                @click="pending.action === 'restore' ? restore(p.name) : remove(p.name)"
              />
              <Button
                size="small"
                text
                severity="secondary"
                label="Cancel"
                :aria-label="`Cancel, keep ${p.name}`"
                :disabled="busy"
                @click="cancelPending"
              />
            </div>
          </template>
          <div v-else class="profiles-item-actions">
            <Button
              v-if="p.name !== current || modified"
              size="small"
              text
              label="Use"
              :aria-label="`Use ${p.name}`"
              :disabled="locked"
              @click="run(async () => onUse(p.name))"
            />
            <Button
              size="small"
              text
              label="Edit"
              :aria-label="`Edit ${p.name}`"
              data-action="edit"
              @click="edit(p)"
            />
            <Button
              v-if="p.builtin"
              size="small"
              text
              label="Restore defaults"
              :aria-label="`Restore defaults for ${p.name}`"
              data-action="restore"
              :disabled="busy || !p.user_edited"
              @click="askConfirm(p.name, 'restore')"
            />
            <Button
              v-if="!p.default"
              size="small"
              text
              label="Make default"
              :aria-label="`Make ${p.name} the default`"
              @click="makeDefault(p.name)"
            />
            <Button
              v-if="!p.default"
              size="small"
              text
              severity="secondary"
              label="Delete"
              :aria-label="`Delete ${p.name}`"
              data-action="delete"
              @click="askConfirm(p.name, 'delete')"
            />
          </div>
        </li>
      </ul>
      <p v-if="locked" class="profiles-hint">Switch once the agent finishes.</p>
      <Button
        size="small"
        severity="secondary"
        label="New profile"
        data-action="new"
        @click="edit(null)"
      />
    </template>

    <template v-if="draft" #footer>
      <span class="settings-modal-error" role="alert">{{ error }}</span>
      <Button severity="secondary" label="Cancel" @click="closeEditor" />
      <Button
        label="Save"
        :icon="busy ? 'pi pi-spin pi-spinner' : undefined"
        v-aria-disabled="busy || !canSave"
        @click="save"
      />
    </template>
  </Modal>
</template>

<script setup lang="ts">
import { vAriaDisabled } from "../utils/ariaDisabled";
import { computed, nextTick, ref, useId, watch } from "vue";
import Button from "primevue/button";
import Modal from "./Modal.vue";
import ModelPicker from "./ModelPicker.vue";
import SystemPromptEditor from "./SystemPromptEditor.vue";
import ToolSettings from "./ToolSettings.vue";
import { profilesApi } from "../../services/api";
import { announceA11y } from "../../services/a11yAnnouncer";
import { settingsOf, useProfiles } from "../composables/profiles";
import { prettyModelLabels } from "../../utils/modelNames";
import { COMPACT_IN_PLACE_TOOL, DEFAULT_COMPACT_NUDGE_TOKENS } from "./autoCompaction";
import { serverDefaultModel } from "./selectedModel";
import { normalizeThinkingLevelForModel, type ThinkingLevel } from "./thinkingLevel";
import type { Model, Profile, Settings, TemplateProblem } from "../../types";

const props = defineProps<{
  isOpen: boolean;
  models: Model[];
  tools: { name: string; summary: string; default_on: boolean }[];
  /** The profile the settings in effect came from. */
  current: string;
  /** Whether those settings have since moved away from it. */
  modified: boolean;
  /** Switches the settings in effect to the named profile. */
  onUse: (name: string) => Promise<void> | void;
  /** Called after a profile's settings are saved. */
  onSaved: (name: string) => void;
  /** Whether switching profiles has to wait, for the agent to finish. */
  locked: boolean;
}>();
const emit = defineEmits<{ (e: "close"): void }>();

type Draft = { isNew: boolean; name: string; settings: Settings };

const { profiles, reloadProfiles } = useProfiles();
const pending = ref<{ name: string; action: "delete" | "restore" } | null>(null);
const error = ref("");
const busy = ref(false);
const draft = ref<Draft | null>(null);
const promptProblem = ref<TemplateProblem | null>(null);
const listRef = ref<HTMLElement | null>(null);
const editorRef = ref<HTMLElement | null>(null);
const confirmHintId = useId();
const keepWarmId = useId();
const keepWarmHintId = useId();

function setKeepWarm(value: string) {
  const minutes = Math.max(0, Math.floor(Number(value) || 0));
  draft.value!.settings.cache_keep_warm_minutes = minutes;
}
// The profile whose Edit opened the editor ("" for New profile), so closing
// it puts focus back there.
let editOrigin: string | null = null;

// Focuses a button in the list: the named profile's action, or New profile
// when the profile is gone or the action isn't offered.
async function focusAction(name: string, action: string) {
  await nextTick();
  const list = listRef.value;
  const row = list?.querySelector<HTMLElement>(`[data-profile="${CSS.escape(name)}"]`);
  const target =
    row?.querySelector<HTMLButtonElement>(`[data-action="${action}"]:not(:disabled)`) ??
    row?.querySelector<HTMLButtonElement>('[data-action="edit"]') ??
    list?.parentElement?.querySelector<HTMLButtonElement>('[data-action="new"]');
  target?.focus();
}

async function askConfirm(name: string, action: "delete" | "restore") {
  pending.value = { name, action };
  await focusAction(name, "confirm");
}

function cancelPending() {
  const p = pending.value;
  pending.value = null;
  if (p) void focusAction(p.name, p.action);
}

async function makeDefault(name: string) {
  if (await run(() => profilesApi.makeDefault(name))) {
    announceA11y(`${name} is now the default profile.`);
    await focusAction(name, "edit");
  }
}

async function closeEditor() {
  draft.value = null;
  const origin = editOrigin;
  editOrigin = null;
  if (origin !== null) await focusAction(origin, "edit");
}

const defaultModel = serverDefaultModel();
const labels = computed(() => prettyModelLabels(props.models));
const defaultModelLabel = computed(() =>
  defaultModel ? labels.value.get(defaultModel) || defaultModel : "",
);
const title = computed(() =>
  !draft.value ? "Profiles" : draft.value.isNew ? "New profile" : `Profile: ${draft.value.name}`,
);
const canSave = computed(
  () => !!draft.value && !promptProblem.value && (!draft.value.isNew || !!draft.value.name.trim()),
);

watch(
  () => props.isOpen,
  (open) => {
    pending.value = null;
    if (!open) return;
    error.value = "";
    draft.value = null;

    reloadProfiles().catch((err) => (error.value = String(err)));
  },
  { immediate: true },
);
watch(profiles, () => (pending.value = null));
watch(draft, () => (error.value = ""), { deep: true });

function summarize(s: Settings): string {
  // Unset model and reasoning resolve to the server's and the model's
  // defaults.
  const model = s.model || defaultModel;
  const parts = [labels.value.get(model) || model];
  const m = props.models.find((candidate) => candidate.id === model);
  const level = m?.supports_reasoning ? s.thinking_level || m.default_reasoning_level : "";
  if (level) parts.push(`${level} reasoning`);
  const tools = Object.entries(s.tool_overrides);
  if (tools.length) parts.push(tools.map(([name, v]) => `${name} ${v}`).join(", "));
  if (s.tool_overrides[COMPACT_IN_PLACE_TOOL] === "on") {
    const nudge = s.compact_nudge_tokens || DEFAULT_COMPACT_NUDGE_TOKENS;
    parts.push(`compaction nudge ${nudge / 1000}k`);
  }
  if (s.cache_keep_warm_minutes) parts.push(`cache kept warm ${s.cache_keep_warm_minutes} min`);
  parts.push(s.system_prompt ? "custom system prompt" : "built-in system prompt");
  return parts.join(" · ");
}

// Runs a change to the profiles, then shows the result.
async function remove(name: string) {
  if (await run(() => profilesApi.remove(name))) {
    announceA11y(`Deleted profile ${name}.`);
    await focusAction(name, "new");
  }
}

async function restore(name: string) {
  if (!(await run(() => profilesApi.restore(name)))) return;
  props.onSaved(name);
  announceA11y(`Restored ${name} to its built-in defaults.`);
  await focusAction(name, "edit");
}

async function run(action: () => Promise<unknown>): Promise<boolean> {
  error.value = "";
  busy.value = true;
  try {
    await action();
    await reloadProfiles();
    return true;
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err);
    return false;
  } finally {
    busy.value = false;
  }
}

// Edits p, or a new profile starting from the default one's settings.
async function edit(p: Profile | null) {
  pending.value = null;
  editOrigin = p?.name ?? "";
  const from = p ?? profiles.value.find((candidate) => candidate.default);
  const settings = from ? settingsOf(from) : settingsOf(emptySettings());
  promptProblem.value = null;
  draft.value = {
    isNew: !p,
    name: p?.name ?? "",
    settings: { ...settings, tool_overrides: { ...settings.tool_overrides } },
  };
  // The list it came from is gone: start at the editor's first field.
  await nextTick();
  editorRef.value
    ?.querySelector<HTMLElement>('input, [role="combobox"], button, textarea')
    ?.focus();
}

function emptySettings(): Settings {
  return {
    model: "",
    thinking_level: "",
    tool_overrides: {},
    compact_nudge_tokens: 0,
    cache_keep_warm_minutes: 0,
    system_prompt: "",
  };
}

function setModel(id: string) {
  const s = draft.value!.settings;
  s.model = id;
  // Keep the reasoning level if the new model has it.
  const level = normalizeThinkingLevelForModel(
    (s.thinking_level || "default") as ThinkingLevel,
    props.models.find((m) => m.id === (id || defaultModel)),
  );
  s.thinking_level = level === "default" ? "" : level;
}

function setThinking(level: ThinkingLevel) {
  draft.value!.settings.thinking_level = level === "default" ? "" : level;
}

async function save() {
  const d = draft.value!;
  const name = d.name.trim();
  const saved = await run(() =>
    d.isNew ? profilesApi.create(name, d.settings) : profilesApi.update(name, d.settings),
  );
  if (!saved) return;
  props.onSaved(name);
  announceA11y(`Saved profile ${name}.`);
  // Unless another edit has begun meanwhile.
  if (draft.value !== d) return;
  draft.value = null;
  editOrigin = null;
  await focusAction(name, "edit");
}
</script>
