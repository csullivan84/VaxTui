<!-- Server-wide model settings shown at the top of Manage Models: the
     background model (background_model), used for titles, tool installs, Ask
     Shelley and goal checks. Its empty choice names what automatic picks for
     the model last chosen in the composer. -->
<template>
  <section class="model-settings" aria-labelledby="model-settings-heading">
    <h3 id="model-settings-heading" class="model-settings-heading">Background work</h3>
    <div class="model-settings-field">
      <label for="background-model-select">Background model</label>
      <select
        id="background-model-select"
        data-testid="background-model-select"
        :value="chosen"
        :disabled="loading || saving"
        aria-describedby="background-model-help"
        @change="choose(($event.target as HTMLSelectElement).value)"
      >
        <option value="">{{ automaticBackgroundLabel(automaticName) }}</option>
        <option v-for="m in choices" :key="m.id" :value="m.id">{{ m.label }}</option>
      </select>
    </div>
    <p id="background-model-help" class="model-settings-help">
      Used for conversation titles, tool installs, Ask Shelley and goal checks. Automatic picks a
      cheaper model from the conversation's family, and goal checks stay on the conversation's
      model. A weaker model checking a goal may accept it more easily.
    </p>
    <p v-if="error" class="model-settings-error" role="alert">{{ error }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { api, type AvailableModel } from "../../services/api";
import { announceA11y } from "../../services/a11yAnnouncer";
import { prettyModelLabels } from "../../utils/modelNames";
import { automaticBackgroundLabel, backgroundModelAnnouncement } from "../../utils/backgroundModel";
import { storedSelectedModel } from "./selectedModel";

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
  } finally {
    loading.value = false;
  }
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
}

onMounted(load);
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

.model-settings-error {
  margin: 0.375rem 0 0;
  color: var(--error-text);
  font-size: var(--font-size-12);
}
</style>
