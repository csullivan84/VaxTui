<!-- Move a conversation to another machine: an SSH host ([user@]host or a
     ~/.ssh/config alias) and a directory there, or back to this host. Adapted
     from upstream's ConversationMachineDialog (4c255562), which opens from
     workspace mode; here it opens from the overflow menu and the command
     palette. The server checks the host and directory before anything moves;
     its refusal is shown and spoken as an alert. A move is announced: where the
     conversation now works. While it moves, every control keeps its focus
     (readonly, aria-disabled) rather than being disabled under VoiceOver, and
     the dialog stays open until the server answers. -->
<template>
  <Modal :is-open="true" title="Move to another machine" @close="!moving && emit('close')">
    <form id="conversation-machine-form" class="conversation-machine-form" @submit.prevent="move">
      <p class="conversation-machine-now">{{ nowText }}</p>
      <fieldset class="conversation-machine-where">
        <legend class="sr-only">Where this conversation works</legend>
        <label>
          <input
            ref="hereRadioRef"
            v-model="where"
            type="radio"
            name="conversation-machine-where"
            value="here"
          />
          This host
        </label>
        <label>
          <input
            ref="sshRadioRef"
            v-model="where"
            type="radio"
            name="conversation-machine-where"
            value="ssh"
          />
          An SSH host
        </label>
      </fieldset>
      <template v-if="where === 'ssh'">
        <label for="conversation-machine-host">SSH host</label>
        <input
          id="conversation-machine-host"
          v-model="host"
          autocomplete="off"
          spellcheck="false"
          placeholder="an ssh alias, or user@host"
          aria-describedby="conversation-machine-host-help"
          :readonly="moving"
        />
        <p id="conversation-machine-host-help" class="conversation-machine-help">
          This host's own SSH configuration and keys reach it.
        </p>
      </template>
      <label for="conversation-machine-dir">{{
        where === "ssh" ? "Directory there" : "Directory here"
      }}</label>
      <input
        id="conversation-machine-dir"
        v-model="dirs[where]"
        autocomplete="off"
        spellcheck="false"
        :placeholder="where === 'ssh' ? '/home/me/project' : 'the directory it had here'"
        :readonly="moving"
      />
      <p v-if="error" class="error-line" role="alert">{{ error }}</p>
    </form>
    <template #footer>
      <Button
        label="Cancel"
        text
        severity="secondary"
        :aria-disabled="moving ? 'true' : undefined"
        @click="!moving && emit('close')"
      />
      <Button
        type="submit"
        form="conversation-machine-form"
        :label="moving ? 'Moving…' : 'Move'"
        :icon="moving ? 'pi pi-spin pi-spinner' : undefined"
        :aria-disabled="moving ? 'true' : undefined"
      />
    </template>
  </Modal>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref } from "vue";
import Button from "primevue/button";
import { api } from "../../services/api";
import { announceA11y } from "../../services/a11yAnnouncer";
import { machineWhere } from "../../utils/conversationMachine";
import Modal from "./Modal.vue";

const props = defineProps<{
  conversationId: string;
  // The SSH host it works on now; "" for this host.
  sshHost: string;
  cwd: string;
}>();
const emit = defineEmits<{
  (e: "close"): void;
  (e: "moved", sshHost: string, cwd: string): void;
}>();

const where = ref<"here" | "ssh">(props.sshHost ? "ssh" : "here");
const host = ref(props.sshHost);
// One directory per choice: the remote cwd is no directory here, and an
// empty one here is the directory it had here.
const dirs = reactive({ here: "", ssh: props.sshHost ? props.cwd : "" });
const moving = ref(false);
const error = ref("");
const hereRadioRef = ref<HTMLInputElement | null>(null);
const sshRadioRef = ref<HTMLInputElement | null>(null);

const nowText = computed(() => `Now: ${machineWhere(props.sshHost, props.cwd)}.`);

// Focus the checked choice, so the first thing heard is where it works now.
onMounted(() =>
  nextTick(() => (where.value === "ssh" ? sshRadioRef : hereRadioRef).value?.focus()),
);

async function move() {
  if (moving.value) return;
  const target = where.value === "ssh" ? host.value.trim() : "";
  if (where.value === "ssh" && !target) {
    error.value = "Enter the SSH host.";
    return;
  }
  moving.value = true;
  error.value = "";
  try {
    const result = await api.moveConversation(
      props.conversationId,
      target,
      dirs[where.value].trim(),
    );
    const cwd = result.conversation.cwd ?? "";
    announceA11y(`Now working on ${machineWhere(result.ssh_host, cwd)}.`);
    emit("moved", result.ssh_host, cwd);
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err);
  } finally {
    moving.value = false;
  }
}
</script>
