import {
  MENU_COMBOS,
  CHAT_INTERFACE_ACTIONS,
  menuShortcutLabel,
  menuShortcutAriaKeys,
  comboMatches,
  matchChatInterfaceAction,
  platformIsMac,
  type MenuActionId,
} from "./menuShortcuts";

let passed = 0;
let failed = 0;
function assert(cond: boolean, msg: string) {
  if (cond) passed++;
  else {
    failed++;
    console.error(`FAIL: ${msg}`);
  }
}

assert(platformIsMac("MacIntel"), "MacIntel is detected as macOS");
assert(!platformIsMac("Linux x86_64"), "Linux is not detected as macOS");

// Every action has a combo, and combos are unique by (mod, alt, shift, code).
const ids: MenuActionId[] = [
  "commandPalette",
  "diffs",
  "gitGraph",
  "terminal",
  "archive",
  "export",
  "editAgentsMd",
  "editFile",
  "checkVersion",
  "brevity",
  "recordAudio",
  "recordScreen",
];
for (const id of ids) {
  assert(!!MENU_COMBOS[id], `combo exists for ${id}`);
}
const sigs = ids.map((id) => {
  const c = MENU_COMBOS[id];
  return `${c.mod}|${!!c.alt}|${c.shift}|${c.code}`;
});
assert(new Set(sigs).size === sigs.length, `combos are unique: ${sigs.join(", ")}`);

// Non-mac labels.
assert(menuShortcutLabel("commandPalette", false) === "Ctrl+K", "commandPalette label");
assert(menuShortcutLabel("diffs", false) === "Ctrl+Shift+D", "diffs label");
assert(menuShortcutLabel("gitGraph", false) === "Ctrl+Shift+G", "gitGraph label");
assert(menuShortcutLabel("terminal", false) === "Ctrl+`", "terminal label (ctrl, no shift)");
assert(menuShortcutLabel("archive", false) === "Ctrl+Shift+X", "archive label");
assert(menuShortcutLabel("export", false) === "Ctrl+Shift+E", "export label");
assert(menuShortcutLabel("editAgentsMd", false) === "Ctrl+Shift+,", "editAgentsMd label");
assert(menuShortcutLabel("editFile", false) === "Ctrl+P", "editFile label");
assert(menuShortcutLabel("checkVersion", false) === "Ctrl+Shift+U", "checkVersion label");
assert(menuShortcutLabel("diffs", true) === "⌘⇧D", "macOS command label");
assert(
  menuShortcutLabel("terminal", true) === "⌃` / ⌃⇧@ (JIS)",
  "macOS control label with the JIS alias",
);
assert(menuShortcutLabel("recordScreen", true) === "⌘⌥⇧M", "macOS screen recording label");

assert(menuShortcutLabel("recordAudio", false) === "Ctrl+Shift+M", "audio recording label");
assert(menuShortcutLabel("recordScreen", false) === "Ctrl+Alt+Shift+M", "screen recording label");
assert(menuShortcutLabel("brevity", false) === "Ctrl+Shift+Y", "brevity label");
assert(menuShortcutLabel("brevity", true) === "⌘⇧Y", "macOS brevity label");
assert(menuShortcutAriaKeys("brevity", false) === "Control+Shift+Y", "brevity aria-keyshortcuts");
assert(menuShortcutAriaKeys("brevity", true) === "Meta+Shift+Y", "macOS brevity aria-keyshortcuts");
assert(
  menuShortcutAriaKeys("terminal", true) === "Control+` Control+Shift+@",
  "terminal aria-keyshortcuts list the JIS alias on macOS",
);
assert(menuShortcutAriaKeys("terminal", false) === "Control+`", "terminal aria-keyshortcuts");
assert(
  menuShortcutAriaKeys("recordScreen", false) === "Control+Alt+Shift+M",
  "screen recording aria-keyshortcuts",
);

// Helper to fabricate a keydown-like event.
function ev(part: Partial<KeyboardEvent>): KeyboardEvent {
  return {
    code: "",
    ctrlKey: false,
    metaKey: false,
    shiftKey: false,
    altKey: false,
    ...part,
  } as KeyboardEvent;
}

// comboMatches: exact modifier + physical key.
assert(
  comboMatches(ev({ code: "KeyP", key: "з", ctrlKey: true }), MENU_COMBOS.editFile, false),
  "editFile uses physical KeyP regardless of keyboard layout",
);
assert(
  comboMatches(ev({ code: "KeyD", ctrlKey: true, shiftKey: true }), MENU_COMBOS.diffs, false),
  "diffs matches Ctrl+Shift+D",
);
assert(
  !comboMatches(ev({ code: "KeyD", ctrlKey: true }), MENU_COMBOS.diffs, false),
  "diffs needs shift",
);
assert(
  !comboMatches(
    ev({ code: "KeyD", ctrlKey: true, shiftKey: true, altKey: true }),
    MENU_COMBOS.diffs,
    false,
  ),
  "alt disqualifies",
);
assert(
  !comboMatches(
    ev({ code: "KeyD", ctrlKey: true, shiftKey: true, metaKey: true }),
    MENU_COMBOS.diffs,
    false,
  ),
  "meta disqualifies off-mac",
);
assert(
  comboMatches(ev({ code: "Backquote", ctrlKey: true }), MENU_COMBOS.terminal, false),
  "terminal matches Ctrl+`",
);
assert(
  !comboMatches(
    ev({ code: "Backquote", ctrlKey: true, shiftKey: true }),
    MENU_COMBOS.terminal,
    false,
  ),
  "terminal rejects shift",
);

assert(
  comboMatches(ev({ code: "KeyM", ctrlKey: true, shiftKey: true }), MENU_COMBOS.recordAudio, false),
  "audio matches Ctrl+Shift+M",
);
assert(
  !comboMatches(ev({ code: "KeyM", ctrlKey: true }), MENU_COMBOS.recordAudio, false),
  "audio needs shift",
);
assert(
  !comboMatches(
    ev({ code: "KeyM", ctrlKey: true, shiftKey: true, altKey: true }),
    MENU_COMBOS.recordAudio,
    false,
  ),
  "audio rejects alt",
);
assert(
  comboMatches(
    ev({ code: "KeyM", ctrlKey: true, shiftKey: true, altKey: true }),
    MENU_COMBOS.recordScreen,
    false,
  ),
  "screen matches Ctrl+Alt+Shift+M",
);
assert(
  !comboMatches(
    ev({ code: "KeyM", ctrlKey: true, shiftKey: true }),
    MENU_COMBOS.recordScreen,
    false,
  ),
  "screen needs alt",
);
assert(
  matchChatInterfaceAction(ev({ code: "KeyM", ctrlKey: true, shiftKey: true }), false) === null,
  "recording is NOT ChatInterface-owned",
);

// Mac JIS types backtick with Control+Shift+@ (code BracketLeft, key "`").
const jis = (part: Partial<KeyboardEvent>) =>
  ev({ code: "BracketLeft", key: "`", ctrlKey: true, shiftKey: true, ...part });
assert(matchChatInterfaceAction(jis({}), true) === "terminal", "Control+Shift+@ on Mac JIS");
assert(matchChatInterfaceAction(jis({}), false) === null, "the JIS alias is Mac only");
assert(matchChatInterfaceAction(jis({ ctrlKey: false }), true) === null, "typing a backtick");
assert(matchChatInterfaceAction(jis({ metaKey: true }), true) === null, "extra Command");
assert(matchChatInterfaceAction(jis({ altKey: true }), true) === null, "extra Option");
assert(matchChatInterfaceAction(jis({ key: "@", shiftKey: false }), true) === null, "no Shift");
assert(
  matchChatInterfaceAction(jis({ key: "{" }), true) === null,
  "Control+Shift+[ on a US layout is not the JIS alias",
);

// matchChatInterfaceAction only returns ChatInterface-owned actions.
assert(
  matchChatInterfaceAction(ev({ code: "KeyD", ctrlKey: true, shiftKey: true }), false) === "diffs",
  "matches diffs",
);
assert(
  matchChatInterfaceAction(ev({ code: "Backquote", ctrlKey: true }), false) === "terminal",
  "matches terminal",
);
assert(
  matchChatInterfaceAction(ev({ code: "KeyY", ctrlKey: true, shiftKey: true }), false) ===
    "brevity",
  "matches brevity",
);
assert(
  matchChatInterfaceAction(ev({ code: "KeyY", metaKey: true, shiftKey: true }), true) === "brevity",
  "matches brevity with Command on macOS",
);
assert(
  matchChatInterfaceAction(
    ev({ code: "KeyY", ctrlKey: true, altKey: true, shiftKey: true }),
    true,
  ) === null,
  "Control+Option is never brevity (VoiceOver's modifier)",
);
assert(
  matchChatInterfaceAction(ev({ code: "KeyY", ctrlKey: true }), false) === null,
  "brevity needs shift",
);
assert(
  matchChatInterfaceAction(ev({ code: "KeyK", ctrlKey: true }), false) === null,
  "palette is NOT ChatInterface-owned",
);
assert(
  matchChatInterfaceAction(ev({ code: "KeyP", ctrlKey: true }), false) === null,
  "editFile is NOT ChatInterface-owned",
);
assert(
  matchChatInterfaceAction(ev({ code: "KeyZ", ctrlKey: true }), false) === null,
  "unmapped key is null",
);
assert(
  matchChatInterfaceAction(ev({ code: "KeyD", metaKey: true, shiftKey: true }), true) === "diffs",
  "macOS matches Command+Shift+D",
);

// CHAT_INTERFACE_ACTIONS excludes palette + editFile.
assert(!CHAT_INTERFACE_ACTIONS.includes("commandPalette"), "list excludes commandPalette");
assert(!CHAT_INTERFACE_ACTIONS.includes("editFile"), "list excludes editFile");
assert(CHAT_INTERFACE_ACTIONS.includes("brevity"), "list includes brevity");
assert(CHAT_INTERFACE_ACTIONS.length === 8, "eight ChatInterface-owned actions");

if (failed > 0) {
  console.error(`\n${failed} assertion(s) failed, ${passed} passed`);
  process.exit(1);
}
console.log(`\u2713 menuShortcuts: ${passed} assertions passed`);
