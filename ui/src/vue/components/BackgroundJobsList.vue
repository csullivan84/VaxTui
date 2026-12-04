<template>
  <div ref="listRef" class="running-commands" role="group" aria-label="Commands" tabindex="-1">
    <div v-if="error" class="background-jobs-error">{{ error }}</div>
    <div v-if="liveJobs === null" class="background-jobs-empty">{{ error ? "" : "Loading…" }}</div>
    <div v-else-if="jobs.length === 0" class="background-jobs-empty">No running jobs.</div>
    <div
      v-for="job in jobs"
      :key="job.job_id"
      class="running-command"
      data-testid="background-job"
      :data-job-id="job.job_id"
    >
      <!-- Where focus goes when this row's Stop button leaves. -->
      <div class="running-command-heading" tabindex="-1">
        <span class="running-command-kind">Command</span>
        <RunningToolTime
          v-if="runningIds.has(job.job_id)"
          v-slot="{ elapsed }"
          class="running-command-time"
          :start-time="job.started_at"
        >
          Running · {{ elapsed }}
        </RunningToolTime>
        <span v-else class="running-command-time">Finished</span>
        <button
          v-if="runningIds.has(job.job_id)"
          type="button"
          class="running-command-stop"
          data-testid="background-job-kill"
          :aria-disabled="killing.has(job.job_id) ? 'true' : undefined"
          :aria-label="`Stop command: ${job.command}`"
          @click="stopJob(job)"
        >
          {{ killing.has(job.job_id) ? "Stopping…" : "Stop command" }}
        </button>
      </div>
      <div class="running-command-body">
        <pre class="running-command-name" data-testid="background-job-command">{{
          job.command
        }}</pre>
        <div class="running-command-output-heading">Output</div>
        <pre class="running-command-output" data-testid="background-job-tail">{{
          job.tail || "No output yet."
        }}</pre>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, inject, nextTick, ref, watch } from "vue";
import type { BackgroundJob } from "../../services/api";
import { BackgroundJobsKey } from "../composables/backgroundJobs";
import { announceErrorOnce } from "../composables/announceErrorOnce";
import { announceA11y } from "../../services/a11yAnnouncer";
import { shortCommand } from "./tools/bashToolA11y";
import RunningToolTime from "./tools/RunningToolTime.vue";

defineProps<{ jobs: BackgroundJob[] }>();

const backgroundJobs = inject(BackgroundJobsKey);
if (!backgroundJobs) throw new Error("BackgroundJobsList requires BackgroundJobsKey");
const { jobs: liveJobs, error, killing, stop } = backgroundJobs;
const runningIds = computed(() => new Set((liveJobs.value ?? []).map((job) => job.job_id)));
// Polls repeat the same error every 3 s; say each once. A failed stop is
// spoken this way too ("Failed to kill background job: …").
announceErrorOnce(error, "Commands");
// A focused Stop button leaves when its command ends (stopped here or done by
// itself). Keep focus in the same row, on its heading ("Command Finished"),
// instead of dropping it to the page.
const listRef = ref<HTMLElement | null>(null);
watch(
  runningIds,
  (ids) => {
    const list = listRef.value;
    const focused = document.activeElement;
    if (!list || !(focused instanceof HTMLElement) || !list.contains(focused)) return;
    if (!focused.matches(".running-command-stop")) return;
    const jobId = focused.closest<HTMLElement>("[data-job-id]")?.dataset.jobId;
    if (!jobId || ids.has(jobId)) return;
    void nextTick(() => {
      if (document.activeElement && document.activeElement !== document.body) return;
      const heading = list.querySelector<HTMLElement>(
        `[data-job-id="${CSS.escape(jobId)}"] .running-command-heading`,
      );
      (heading ?? list).focus({ preventScroll: true });
    });
  },
  { flush: "pre" },
);
async function stopJob(job: BackgroundJob) {
  // aria-disabled, not disabled: disabling the focused button would drop
  // keyboard focus to the page.
  if (killing.value.has(job.job_id)) return;
  // Held: a stopped job wakes the agent, and "Agent working" follows at once.
  if (await stop(job.job_id)) {
    announceA11y(`Command stopped: ${shortCommand(job.command)}.`, "polite", { hold: true });
  }
}
</script>

<style scoped>
.running-command + .running-command {
  border-top: 1px solid var(--border);
}

.running-command-heading {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 14px;
}

.running-command-name {
  margin: 0 0 12px;
  max-height: 160px;
  overflow: auto;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  color: var(--text-primary);
  font: var(--font-size-12)/1.6 var(--font-mono);
}

.running-command-kind,
.running-command-time {
  flex-shrink: 0;
  color: var(--text-secondary);
  font-size: var(--font-size-12);
}

.running-command-body {
  padding: 0 14px 14px;
}

.running-command-output-heading {
  margin-bottom: 8px;
  color: var(--text-secondary);
  font-size: var(--font-size-12);
}

.running-command-stop {
  margin-left: auto;
  padding: 5px 9px;
  border: 1px solid var(--border);
  border-radius: 5px;
  background: transparent;
  color: var(--text-primary);
  font: inherit;
  cursor: pointer;
}

.running-command-stop:hover {
  background: var(--bg-secondary);
}

.running-command-stop[aria-disabled="true"] {
  color: var(--text-secondary);
  cursor: default;
}

.running-command-output {
  margin: 0;
  padding: 12px;

  border-radius: 6px;
  background: var(--bg-secondary);
  color: var(--text-secondary);
  font-size: var(--font-size-12);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-height: 160px;
  overflow: auto;
}
</style>
