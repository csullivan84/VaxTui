import {
  backgroundJobOutcomeAnnouncement,
  bashCompletionAnnouncement,
  completionKind,
  shortCommand,
  terminalOutputLabel,
  terminalToggleLabel,
  sshTargetOf,
} from "./bashToolA11y";

function check(name: string, actual: unknown, expected: unknown) {
  if (JSON.stringify(actual) !== JSON.stringify(expected)) {
    throw new Error(`${name}: got ${JSON.stringify(actual)}, want ${JSON.stringify(expected)}`);
  }
}

check("shortCommand trims whitespace", shortCommand("  ls   -la  "), "ls -la");
check("shortCommand truncates", shortCommand("a".repeat(100), 10), "aaaaaaaaaa…");

check(
  "output label includes command",
  terminalOutputLabel("ls -la"),
  "Terminal output for `ls -la`",
);

check("toggle expand label", terminalToggleLabel(false, "pwd"), "Expand terminal output for `pwd`");
check(
  "toggle collapse label",
  terminalToggleLabel(true, "pwd"),
  "Collapse terminal output for `pwd`",
);

check(
  "toggle label names another machine",
  terminalToggleLabel(false, "pwd", "lifecore-a"),
  "Expand terminal output for `pwd` on lifecore-a",
);
check(
  "ssh_target of a call on another machine",
  sshTargetOf({ command: "pwd", ssh_target: "lifecore-a" }),
  "lifecore-a",
);
check(
  "ssh_target localhost is this host",
  sshTargetOf({ command: "pwd", ssh_target: "localhost" }),
  "",
);
check("no ssh_target is this host", sshTargetOf({ command: "pwd" }), "");

check("success announce", bashCompletionAnnouncement("ls", "success"), "Command finished: `ls`");
check("error announce", bashCompletionAnnouncement("false", "error"), "Command failed: `false`");
check(
  "cancelled announce",
  bashCompletionAnnouncement("sleep 9", "cancelled"),
  "Command cancelled: `sleep 9`",
);

check("kind success", completionKind(false, false), "success");
check("kind error", completionKind(true, false), "error");
check("kind cancelled", completionKind(true, true), "cancelled");
check("kind background", completionKind(false, false, true), "background");
check(
  "background announce",
  bashCompletionAnnouncement("make serve", "background"),
  "Command moved to the background: `make serve`",
);

check(
  "error announce says the exit code",
  bashCompletionAnnouncement("exit 7", "error", 7),
  "Command failed, exit code 7: `exit 7`",
);
check(
  "success stays short",
  bashCompletionAnnouncement("true", "success", 0),
  "Command finished: `true`",
);

const outcome = { command: "npm test", duration: "3s", logPath: "/tmp/x", tail: "" };
check(
  "background job success is polite",
  backgroundJobOutcomeAnnouncement({ ...outcome, exitCode: 0 }),
  { text: "Background job finished, exit 0: `npm test`", politeness: "polite" },
);
check(
  "background job failure is assertive",
  backgroundJobOutcomeAnnouncement({ ...outcome, exitCode: 1 }),
  { text: "Background job failed, exit 1: `npm test`", politeness: "assertive" },
);
check(
  "lost background job is assertive",
  backgroundJobOutcomeAnnouncement({ ...outcome, exitCode: null, duration: "" }),
  { text: "Background job lost: `npm test`", politeness: "assertive" },
);
check(
  "a job the user stopped was already spoken when stopped",
  backgroundJobOutcomeAnnouncement({ ...outcome, exitCode: 143, stoppedByUser: true }),
  null,
);

console.log("bashToolA11y tests passed");
