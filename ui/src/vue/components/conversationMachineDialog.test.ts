import assert from "node:assert/strict";
import { mountVueComponent } from "../../../scripts/vue-component-test";

// The move dialog for a conversation that already works on an SSH host:
// VoiceOver starts on the checked choice, moving back here sends no remote
// directory, and while a move runs the dialog stays open, so its outcome
// is shown and spoken.

const originalFetch = globalThis.fetch;
const sent: unknown[] = [];
let answer: (response: Response) => void = () => {};
globalThis.fetch = (input, init) => {
  assert.equal(input, "/api/conversation/fixture-remote/machine");
  assert.equal(init?.method, "PUT");
  sent.push(JSON.parse(String(init?.body)));
  return new Promise<Response>((resolve) => (answer = resolve));
};

let closes = 0;
const fixture = await mountVueComponent(
  "src/vue/components/ConversationMachineDialog.vue",
  {
    conversationId: "fixture-remote",
    sshHost: "build-box",
    cwd: "/home/dev/project",
    onClose: () => closes++,
  },
  {
    childStubs: {
      // Modal's own close paths (Escape, its close button) emit close.
      "Modal.vue":
        "import {h} from 'vue'; export default { emits:['close'], render(){ return h('div', {role:'dialog'}, [" +
        "h('button', {class:'modal-close', onClick:()=>this.$emit('close')}, 'Close'), " +
        "this.$slots.default?.(), this.$slots.footer?.()]); } };",
    },
    moduleStubs: {
      "primevue/button":
        "import {h} from 'vue'; export default { props:['label'], render(){ return h('button', {type:'button'}, this.label); } };",
    },
  },
);
const { container, document, flush } = fixture;
// v-model on a text field checks the focused element against these on update.
Object.assign(globalThis, {
  Document: fixture.window.Document,
  ShadowRoot: fixture.window.ShadowRoot,
});
const radio = (value: string) =>
  container.querySelector<HTMLInputElement>(`input[type=radio][value=${value}]`)!;
const dirField = () => container.querySelector<HTMLInputElement>("#conversation-machine-dir")!;
const choose = async (value: string) => {
  radio(value).click();
  await flush();
};
try {
  await flush();
  assert.equal(document.activeElement, radio("ssh"), "focus starts on the checked choice");
  assert.ok(radio("ssh").checked);
  assert.equal(dirField().value, "/home/dev/project");

  await choose("here");
  assert.equal(dirField().value, "", "the directory here starts empty: the one it had here");
  assert.equal(dirField().placeholder, "the directory it had here");
  await choose("ssh");
  assert.equal(dirField().value, "/home/dev/project", "the directory there is kept");
  await choose("here");

  container.querySelector("form")!.requestSubmit();
  await flush();
  assert.deepEqual(sent, [{ host: "", dir: "" }]);

  // Escape or the close button while it moves leaves the dialog open.
  container.querySelector<HTMLButtonElement>(".modal-close")!.click();
  await flush();
  assert.equal(closes, 0, "no close while moving");
  answer(new Response("this host has no directory /tmp/gone", { status: 400 }));
  for (let i = 0; i < 4; i++) await flush();
  assert.match(
    container.querySelector('[role="alert"]')?.textContent ?? "",
    /this host has no directory/,
  );
  container.querySelector<HTMLButtonElement>(".modal-close")!.click();
  await flush();
  assert.equal(closes, 1, "closes once the move is over");
} finally {
  fixture.close();
  globalThis.fetch = originalFetch;
}
console.log("Move dialog for a remote conversation: focus, move back, no close mid-move");
