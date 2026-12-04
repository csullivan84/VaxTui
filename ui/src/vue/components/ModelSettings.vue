<!-- Server-wide model settings shown at the top of Manage Models: the
     background model (background_model), used for titles, chapters, name and
     tag suggestions, tool installs, Ask Shelley and goal checks, whose empty choice names what automatic picks for
     the model last chosen in the composer; and the daily spend limit
     (daily_spend_limit_usd), with today's estimated spend. Controls stay
     enabled while saving (a disabled control drops VoiceOver focus); errors
     are spoken once through announceA11y and kept in the field's
     description. -->
<template>
  <section
    class="model-settings"
    aria-labelledby="model-settings-heading"
    :aria-busy="loading || saving"
  >
    <h3 id="model-settings-heading" class="model-settings-heading">Background work</h3>
    <div class="model-settings-field">
      <label for="background-model-select">Background model</label>
      <select
        id="background-model-select"
        data-testid="background-model-select"
        :value="chosen"
        :aria-describedby="error ? 'background-model-help background-model-error' : 'background-model-help'"
        @change="onSelect($event.target as HTMLSelectElement)"
      >
        <option value="">{{ automaticBackgroundLabel(automaticName) }}</option>
        <option v-for="m in choices" :key="m.id" :value="m.id">{{ m.label }}</option>
      </select>
    </div>
    <p id="background-model-help" class="model-settings-help">
      Used for conversation titles, chapters, name and tag suggestions, tool installs, Ask Shelley
      and goal checks. Automatic picks a cheaper model from the conversation's family, and goal
      checks stay on the conversation's model. A weaker model checking a goal may accept it more easily.
    </p>
    <p v-if="error" id="background-model-error" class="model-settings-error">{{ error }}</p>
  </section>
  <section class="model-settings" aria-labelledby="daily-spend-heading" :aria-busy="savingLimit">
    <h3 id="daily-spend-heading" class="model-settings-heading">Daily spend</h3>
    <form class="model-settings-field" @submit.prevent="saveLimit">
      <label for="daily-spend-limit">Daily spend limit in US dollars</label>
      <input
        id="daily-spend-limit"
        v-model="limitInput"
        type="text"
        inputmode="decimal"
        placeholder="No limit"
        autocomplete="off"
        :aria-describedby="
          limitError
            ? 'daily-spend-summary daily-spend-help daily-spend-error'
            : 'daily-spend-summary daily-spend-help'
        "
        :readonly="savingLimit"
      />
      <button type="submit" class="model-settings-save" :aria-disabled="savingLimit">
        Save limit
      </button>
    </form>
    <p id="daily-spend-summary" class="model-settings-help" data-testid="daily-spend-summary">
      {{ spend ? spendSummary(spend) : "" }}
    </p>
    <p id="daily-spend-help" class="model-settings-help">
      Empty means no limit. At the limit every new model request is refused until the limit is
      raised or the server's day ends. Spend is the provider's reported cost, else an estimate from
      models.dev prices; the provider's bill may differ. Replies with no known price, and recording
      transcription, are not counted; transcription is refused at the limit too.
    </p>
    <p v-if="limitError" id="daily-spend-error" class="model-settings-error">{{ limitError }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { api, type AvailableModel } from "../../services/api";
import { announceA11y } from "../../services/a11yAnnouncer";
import { prettyModelLabels } from "../../utils/modelNames";
import { automaticBackgroundLabel, backgroundModelAnnouncement } from "../../utils/backgroundModel";
import { storedSelectedModel } from "./selectedModel";
import { dailySpendLimitAnnouncement, spendSummary } from "../../utils/dailySpend";
import type { DailySpendStatus } from "../../generated-types";

const models = ref<AvailableModel[]>([]);
const chosen = ref("");
const automaticName = ref("");
const loading = ref(true);
const saving = ref(false);
const error = ref<string | null>(null);

const choices = computed(() => {
  const ready = models.value.filter((m) => m.ready && m.id !== "predictable");
  const labels = prettyModelLabels(ready);
  const list = ready.map((m) => ({ id: m.id, label: labels.get(m.id) || m.id }));
  // A chosen model that is no longer ready stays visible so the field is honest.
  if (chosen.value && !list.some((m) => m.id === chosen.value)) {
    list.unshift({ id: chosen.value, label: `${chosen.value} (unavailable)` });
  }
  return list;
});

async function load() {
  loading.value = true;
  error.value = null;
  try {
    const [list, info] = await Promise.all([
      api.getModels(),
      api.getBackgroundModel(storedSelectedModel()),
    ]);
    models.value = list;
    chosen.value = info.model;
    automaticName.value = info.automatic_display_name;
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err);
    announceA11y(`Background model not loaded: ${error.value}`, "assertive");
  } finally {
    loading.value = false;
  }
}

// A choice made while another is saving is saved after it; while loading
// there is nothing to choose from yet, so the popup goes back.
let pendingChoice: string | null = null;
function onSelect(el: HTMLSelectElement) {
  if (loading.value) {
    el.value = chosen.value;
    return;
  }
  if (saving.value) {
    pendingChoice = el.value;
    return;
  }
  void choose(el.value);
}

async function choose(id: string) {
  const previous = chosen.value;
  chosen.value = id;
  saving.value = true;
  error.value = null;
  try {
    await api.setSetting("background_model", id);
    const name = id ? (choices.value.find((m) => m.id === id)?.label ?? id) : "";
    announceA11y(backgroundModelAnnouncement(name, automaticName.value), "polite");
  } catch (err) {
    chosen.value = previous;
    error.value = err instanceof Error ? err.message : String(err);
    announceA11y(`Background model not changed: ${error.value}`, "assertive");
  } finally {
    saving.value = false;
  }
  const next = pendingChoice;
  pendingChoice = null;
  if (next !== null && next !== chosen.value) await choose(next);
}

const spend = ref<DailySpendStatus | null>(null);
const limitInput = ref("");
const savingLimit = ref(false);
const limitError = ref<string | null>(null);

function showSpend(status: DailySpendStatus) {
  spend.value = status;
  limitInput.value = status.limit_usd ? String(status.limit_usd) : "";
}

async function loadSpend() {
  try {
    showSpend(await api.getDailySpend());
  } catch (err) {
    limitError.value = err instanceof Error ? err.message : String(err);
    announceA11y(`Daily spend not loaded: ${limitError.value}`, "assertive");
  }
}

async function saveLimit() {
  if (savingLimit.value) return;
  savingLimit.value = true;
  limitError.value = null;
  try {
    await api.setSetting("daily_spend_limit_usd", limitInput.value.trim().replace(/^\$/, ""));
    const status = await api.getDailySpend();
    showSpend(status);
    announceA11y(dailySpendLimitAnnouncement(status), "polite");
  } catch (err) {
    limitError.value = err instanceof Error ? err.message : String(err);
    announceA11y(`Daily spend limit not saved: ${limitError.value}`, "assertive");
  } finally {
    savingLimit.value = false;
  }
}

onMounted(() => {
  void load();
  void loadSpend();
});
</script>

<style scoped>
.model-settings {
  margin: 0.25rem 1rem 0.75rem;
  padding-bottom: 0.75rem;
  border-bottom: 1px solid var(--border);
}

.model-settings-heading {
  margin: 0 0 0.5rem;
  font-size: var(--font-size-13);
  font-weight: 600;
}

.model-settings-field {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  flex-wrap: wrap;
}

.model-settings-field label {
  font-size: var(--font-size-12);
}

.model-settings-field select {
  min-width: 16rem;
}

.model-settings-help {
  margin: 0.375rem 0 0;
  color: var(--text-secondary);
  font-size: var(--font-size-11);
}

.model-settings-save[aria-disabled="true"] {
  opacity: 0.6;
  cursor: progress;
}

.model-settings-error {
  margin: 0.375rem 0 0;
  color: var(--error-text);
  font-size: var(--font-size-12);
}
</style>
