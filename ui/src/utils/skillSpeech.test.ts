import assert from "node:assert/strict";
import { test } from "node:test";
import type { SkillDescriptor } from "../services/api";
import { skillAttachedText, skillOptionLabel, skillRemovedText } from "./skillSpeech";

const skill: SkillDescriptor = { name: "review", description: "Reviews a diff", activate: "" };
const tool: SkillDescriptor = {
  name: "mcp:github.create_issue",
  description: "Opens an issue",
  activate: "",
  mcp_server: "github",
  mcp_tool: "create_issue",
  parameters: {
    properties: { title: { type: "string" }, body: { type: "string" }, repo: { type: "string" } },
    required: ["repo", "title"],
  },
};
const hint = "Unavailable: multiple sources have this name.";

test("an option says what it is, why it can't be chosen, and what a tool needs", () => {
  assert.equal(skillOptionLabel(skill, hint), "review: Reviews a diff");
  assert.equal(
    skillOptionLabel(tool, hint),
    "create_issue, tool from github: Opens an issue. Required: repo, title.",
  );
  assert.equal(
    skillOptionLabel({ ...skill, unavailable: true }, hint),
    "review, Unavailable: multiple sources have this name. Reviews a diff",
  );
  assert.equal(
    skillOptionLabel({ ...tool, parameters: { properties: {} } }, hint),
    "create_issue, tool from github: Opens an issue",
  );
});

test("attaching and removing name tools by their server", () => {
  assert.equal(skillAttachedText(skill), "Skill review attached.");
  assert.equal(skillAttachedText(tool), "Tool create_issue from github attached.");
  assert.equal(skillRemovedText(skill), "Skill review removed.");
  assert.equal(skillRemovedText(tool), "Tool create_issue from github removed.");
});
