import assert from "node:assert/strict";
import { SLASH_COMMANDS, slashCommandsForConversation } from "./slashCommands";

function commands(child: boolean, check = false): string[] {
  return slashCommandsForConversation(child, check).map((item) => item.command);
}

assert(commands(false).includes(SLASH_COMMANDS.BTW.command), "top-level conversations offer /btw");
assert(
  commands(false).includes(SLASH_COMMANDS.TOUR.command),
  "top-level conversations offer /tour",
);
assert(
  commands(false).includes(SLASH_COMMANDS.TRANSCRIPTION.command),
  "top-level conversations offer /transcription",
);
assert(!commands(true).includes(SLASH_COMMANDS.BTW.command), "child conversations omit /btw");
assert(!commands(true).includes(SLASH_COMMANDS.TOUR.command), "child conversations omit /tour");
assert(
  commands(false).includes(SLASH_COMMANDS.GOAL.command),
  "top-level conversations offer /goal",
);
assert(!commands(true).includes(SLASH_COMMANDS.GOAL.command), "child conversations omit /goal");
assert(commands(true).includes(SLASH_COMMANDS.FORK.command), "child conversations retain commands");

assert(
  commands(false).includes(SLASH_COMMANDS.SKILLS.command),
  "top-level conversations offer /skills",
);
assert(commands(true).includes(SLASH_COMMANDS.SKILLS.command), "child conversations offer /skills");
assert(SLASH_COMMANDS.SKILLS.takesArgs, "/skills opens an argument picker instead of dispatching");

// /check is offered only while its feature flag (check-command) is on.
assert(
  !commands(false).includes(SLASH_COMMANDS.CHECK.command),
  "/check is hidden while its flag is off",
);
assert(
  commands(false, true).includes(SLASH_COMMANDS.CHECK.command),
  "/check is offered while its flag is on",
);
