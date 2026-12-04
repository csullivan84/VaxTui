import assert from "node:assert/strict";
import { test } from "node:test";
import { diffTags, parseTagCommand, tagChangesSpoken } from "./tagCommand";

test("/tag sends edits in command order", () => {
  assert.deepEqual(parseTagCommand("+bug -wip -BUG"), [
    { tag: "bug", add: true },
    { tag: "wip", add: false },
    { tag: "BUG", add: false },
  ]);
});

test("tag drafts send only changed tags, ignoring capitalization", () => {
  assert.deepEqual(diffTags(["Infra", "WIP"], ["infra", "docs"]), [
    { tag: "WIP", add: false },
    { tag: "docs", add: true },
  ]);
});

test("/tag rejects unsigned edits", () => {
  assert.throws(() => parseTagCommand("+bug wip"), /Usage/);
  assert.throws(() => parseTagCommand("+"), /Usage/);
});

test("/tag announces only the tags that changed", () => {
  assert.equal(tagChangesSpoken(["infra"], ["infra", "bug", "docs"]), "Added bug, docs.");
  assert.equal(tagChangesSpoken(["infra", "wip"], ["bug"]), "Added bug. Removed infra, wip.");
  // +Infra on a conversation tagged infra and -nope on one without it.
  assert.equal(tagChangesSpoken(["infra"], ["infra"]), "No tags changed.");
});
