<template>
  <form class="model-form" data-testid="model-provider-form" @submit.prevent="save">
    <div v-if="error" class="models-error">
      {{ error }}
    </div>

    <div class="form-group">
      <label :id="typeLabelId">{{ t("providerApiFormat") }}</label>
      <div class="provider-buttons" role="group" :aria-labelledby="typeLabelId">
        <button
          v-for="option in providerTypes"
          :key="option"
          type="button"
          :class="`provider-btn ${providerType === option ? 'selected' : ''}`"
          :aria-pressed="providerType === option"
          :aria-label="PROVIDER_LABELS[option]"
          @click="changeProvider(option)"
        >
          {{ PROVIDER_TAB_LABELS[option] }}
        </button>
      </div>
    </div>

    <div class="form-group">
      <label for="provider-endpoint">{{ t("endpoint") }}</label>
      <ModelEndpointInput
        v-model="endpoint"
        input-id="provider-endpoint"
        :presets="endpointPresets"
      />
    </div>

    <div class="form-group">
      <label for="model-provider-api-key">{{ t("apiKey") }}</label>
      <InputText
        id="model-provider-api-key"
        v-model="apiKey"
        data-testid="provider-api-key"
        :placeholder="provider?.has_api_key ? t('providerApiKeyKeepExisting') : t('enterApiKey')"
        type="password"
        fluid
        :dt="inputFieldDt"
        autocomplete="new-password"
      />
    </div>

    <div class="form-group">
      <label for="model-provider-display-name">{{ t("providerDisplayName") }}</label>
      <InputText
        id="model-provider-display-name"
        v-model="displayName"
        data-testid="provider-display-name"
        :placeholder="t('accountLabelPlaceholder')"
        fluid
        :dt="inputFieldDt"
        autocomplete="organization"
      />
    </div>

    <!-- Spoken through announceA11y when it changes; a region inserted
         with v-if is not reliably read. -->
    <div
      v-if="checkResult"
      :class="['test-result', checkResult.success ? 'success' : 'error']"
      data-testid="provider-check-result"
    >
      {{ checkResult.message }}
    </div>

    <div class="form-actions">
      <Button
        type="button"
        severity="secondary"
        :label="t('cancel')"
        :aria-disabled="saving"
        @click="!saving && emit('close')"
      />
      <Button
        type="button"
        severity="secondary"
        data-testid="provider-check-models"
        :label="checking ? t('checkingModels') : t('checkModels')"
        :disabled="!canCheck"
        :aria-disabled="saving || checking"
        @click="checkModels"
      />
      <Button
        type="submit"
        :label="saving ? t('providerSaving') : provider ? t('save') : t('connectProvider')"
        :disabled="!canCheck"
        :aria-disabled="saving || checking"
      />
    </div>
  </form>
</template>

<script setup lang="ts">
import { computed, ref, useId, watch } from "vue";
import Button from "primevue/button";
import InputText from "primevue/inputtext";
import { useI18n } from "../composables/i18n";
import { announceA11y } from "../../services/a11yAnnouncer";
import { inputFieldDt } from "./configFieldDt";
import ModelEndpointInput from "./ModelEndpointInput.vue";
import {
  DEFAULT_ENDPOINTS,
  endpointPresetsFor,
  providerTypes,
  PROVIDER_LABELS,
  PROVIDER_TAB_LABELS,
} from "./customModelConstants";
import {
  modelProvidersApi,
  type ModelProviderConnection,
  type ModelProviderInput,
  type ModelProviderType,
} from "../../services/api";

const props = defineProps<{ provider: ModelProviderConnection | null }>();
const emit = defineEmits<{
  (e: "saved", provider: ModelProviderConnection): void;
  (e: "close"): void;
}>();
const { t } = useI18n();
const typeLabelId = `provider-type-${useId()}`;

// A connection names the API root; Anthropic's single-model endpoint ends in /messages.
function connectionEndpoint(type: ModelProviderType): string {
  return endpointPresetsFor(type, true)[0]?.url ?? DEFAULT_ENDPOINTS[type];
}

const providerType = ref<ModelProviderType>("anthropic");
const endpoint = ref(connectionEndpoint("anthropic"));
const endpointPresets = computed(() => endpointPresetsFor(providerType.value, true));
const displayName = ref("");
const apiKey = ref("");
const saving = ref(false);
defineExpose({ saving });
const checking = ref(false);
const checkResult = ref<{ success: boolean; message: string } | null>(null);
const canCheck = computed(
  () => !!endpoint.value.trim() && (!!props.provider || !!apiKey.value.trim()),
);
const discoveryInput = computed(() =>
  JSON.stringify([
    props.provider?.provider_id,
    providerType.value,
    endpoint.value.trim(),
    apiKey.value,
  ]),
);
watch(discoveryInput, () => {
  checkResult.value = null;
});
const error = ref<string | null>(null);

function reset() {
  providerType.value = props.provider?.provider_type ?? "anthropic";
  endpoint.value = props.provider?.endpoint ?? connectionEndpoint(providerType.value);
  displayName.value = props.provider?.display_name ?? "";
  apiKey.value = "";
  error.value = null;
  checkResult.value = null;
}

watch(() => props.provider, reset, { immediate: true });

function changeProvider(value: ModelProviderType) {
  const wasPreset = endpointPresets.value.some((preset) => preset.url === endpoint.value);
  providerType.value = value;
  if (wasPreset && !endpointPresets.value.some((preset) => preset.url === endpoint.value)) {
    endpoint.value = connectionEndpoint(value);
  }
}

function providerInput(): ModelProviderInput {
  return {
    provider_type: providerType.value,
    endpoint: endpoint.value.trim(),
    api_key: apiKey.value,
    display_name: displayName.value.trim(),
  };
}

function hostOf(url: string): string {
  try {
    return new URL(url).host || url;
  } catch {
    return url;
  }
}

async function checkModels() {
  if (saving.value || checking.value || !canCheck.value) return;
  const signature = discoveryInput.value;
  checking.value = true;
  checkResult.value = null;
  error.value = null;
  announceA11y(t("providerCheckingAt").replace("{host}", hostOf(endpoint.value.trim())));
  try {
    const models = await modelProvidersApi.check(providerInput(), props.provider?.provider_id);
    if (signature !== discoveryInput.value) return;
    checkResult.value = {
      success: models.length > 0,
      message:
        models.length === 0
          ? t("providerNoModels")
          : t("providerChatModelCount").replace("{count}", String(models.length)) +
            `: ${models
              .slice(0, 5)
              .map((model) => model.id)
              .join(", ")}${models.length > 5 ? ", …" : ""}`,
    };
    announceA11y(checkResult.value.message);
  } catch (err) {
    if (signature === discoveryInput.value) {
      const message = err instanceof Error ? err.message : String(err);
      checkResult.value = { success: false, message };
      announceA11y(message, "assertive");
    }
  } finally {
    checking.value = false;
  }
}

async function save() {
  if (saving.value || checking.value || !canCheck.value) return;
  saving.value = true;
  error.value = null;
  const input = providerInput();
  announceA11y(t("providerConnectingTo").replace("{host}", hostOf(input.endpoint)));
  try {
    const saved = props.provider
      ? await modelProvidersApi.update(props.provider.provider_id, input)
      : await modelProvidersApi.create(input);
    announceA11y(
      t("providerConnected")
        .replace("{name}", saved.display_name || PROVIDER_LABELS[saved.provider_type])
        .replace("{count}", String(saved.model_count)),
    );
    emit("saved", saved);
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err);
    announceA11y(error.value, "assertive");
  } finally {
    saving.value = false;
  }
}
</script>
