<template>
  <div ref="root" class="resource-notice hook-health-notice" data-testid="hook-health-notice">
    <span class="resource-notice-icon" aria-hidden="true">!</span>
    <span class="resource-notice-text">
      <strong role="status" data-testid="hook-health-title">{{
        t("hookFailureTitle").replace("{hook}", "end-of-turn")
      }}</strong>
    </span>
    <button
      ref="trigger"
      type="button"
      class="resource-notice-link"
      :aria-label="t('hookFailureDetails')"
      aria-haspopup="dialog"
      :aria-expanded="open"
      :aria-controls="open ? panelId : undefined"
      @click="panel?.toggle($event)"
    >
      {{ t("noticeDetails") }}
    </button>
    <Popover
      ref="panel"
      :pt="{ root: { id: panelId, 'aria-label': t('hookFailureDetails') } }"
      @show="onShow"
      @hide="onHide"
    >
      <div class="hook-panel notice-popout">
        <header>
          <strong>{{ t("endOfTurnHook") }}</strong><button
            type="button"
            class="btn-icon"
            :aria-label="t('closeDetails')"
            autofocus
            @click="close"
          >
            ×
          </button>
        </header>
        <p>{{ t("hookFollowupFailed") }}</p>
        <dl>
          <dt>{{ t("hookFile") }}</dt>
          <dd><code>end-of-turn</code></dd>
          <dt>{{ t("consecutiveFailures") }}</dt>
          <dd>{{ status.failures }}</dd>
          <template v-if="status.last_failure_at"
            ><dt>{{ t("lastFailure") }}</dt>
            <dd>
              <time :datetime="status.last_failure_at">{{
                new Date(status.last_failure_at).toLocaleString()
              }}</time>
            </dd></template
          >
          <template v-if="status.conversation_id"
            ><dt>{{ t("affectedChat") }}</dt>
            <dd>
              <a :href="`/c/${encodeURIComponent(status.conversation_id)}`">{{
                status.conversation_id
              }}</a>
            </dd></template
          >
        </dl>
        <footer>
          <button
            type="button"
            class="resource-notice-link"
            data-testid="hook-health-troubleshoot"
            :aria-disabled="drafting"
            @click="troubleshoot"
          >
            {{ t("troubleshootHookNewChat") }}
          </button>
          <small>{{ t("hookTroubleshootExplanation") }}</small><small
            v-if="feedback"
            role="alert"
            >{{ feedback }}</small
          >
        </footer>
      </div>
    </Popover>
    <button
      type="button"
      class="btn-icon resource-notice-dismiss"
      :aria-label="t('dismissHookNotice')"
      data-testid="hook-health-dismiss"
      :aria-disabled="busy"
      @click="busy || emit('dismiss', status)"
    >
      ×
    </button>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, ref } from "vue";
import Popover from "primevue/popover";
import type { HookHealthStatus } from "../../types";
import { useI18n } from "../composables/i18n";
import { focusMessageInputIfUnfocused } from "../../utils/focusMessageInput";
import { hookDiagnosticPrompt } from "../../utils/hookHealth";
import { openEditableDraft } from "../composables/editableDraft";
import { useNoticePanel } from "../composables/noticePanel";

// busy covers a dismiss in flight. Busy buttons are aria-disabled, not
// disabled, so they keep focus and a failure leaves the user where they were.
const props = defineProps<{ status: HookHealthStatus; busy: boolean }>();
const emit = defineEmits<{ dismiss: [status: HookHealthStatus] }>();
const { t } = useI18n();

const { panel, trigger, open, panelId, onShow, onHide, close, holdsFocus } = useNoticePanel();
// Focus inside the notice or its open Details when it goes away would fall to
// the page.
const root = ref<HTMLElement>();
onBeforeUnmount(() => {
  if (holdsFocus(root.value)) focusMessageInputIfUnfocused();
});

// The panel closes only once the draft exists, so a failure is spoken and
// shown where the user asked for it.
const drafting = ref(false);
const feedback = ref("");
async function troubleshoot() {
  if (drafting.value) return;
  drafting.value = true;
  feedback.value = "";
  try {
    await openEditableDraft(hookDiagnosticPrompt(props.status), {
      onCreated: () => panel.value?.hide(),
    });
  } catch (error) {
    feedback.value = error instanceof Error ? error.message : String(error);
  } finally {
    drafting.value = false;
  }
}
</script>

<style scoped>
.hook-panel p {
  font-size: 0.85rem;
  margin: 0.6rem 0;
}
.hook-panel dl {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 0.45rem 1rem;
  margin-bottom: 0;
  padding: 0.75rem 0;
  border-top: 1px solid #8884;
}
.hook-panel dt,
.hook-panel small {
  opacity: 0.75;
}
.hook-panel dd {
  margin: 0;
  overflow-wrap: anywhere;
}
</style>
