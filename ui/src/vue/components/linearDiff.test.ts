import assert from "node:assert/strict";
import { changeRuns, describeChange, lineChangeRun, linearDiff } from "./linearDiff";

assert.deepEqual(linearDiff("a\nb\nc", "a\nx\nc"), [
  { kind: "context", text: "a" },
  { kind: "removed", text: "b" },
  { kind: "added", text: "x" },
  { kind: "context", text: "c" },
]);

assert.deepEqual(linearDiff("a\nb\nc\nd", "a\nx\nc\ny\nd"), [
  { kind: "context", text: "a" },
  { kind: "removed", text: "b" },
  { kind: "added", text: "x" },
  { kind: "context", text: "c" },
  { kind: "added", text: "y" },
  { kind: "context", text: "d" },
]);

// Change runs: consecutive added or removed rows, with their line numbers.
const runs = changeRuns(linearDiff("a\nb\nc\nd\ne", "a\nx\nc\ny\nz\nd"));
assert.deepEqual(runs, [
  { start: 1, end: 2, oldFrom: 2, oldTo: 2, newFrom: 2, newTo: 2 },
  { start: 4, end: 5, oldFrom: 0, oldTo: 0, newFrom: 4, newTo: 5 },
  { start: 7, end: 7, oldFrom: 5, oldTo: 5, newFrom: 0, newTo: 0 },
]);
assert.deepEqual(changeRuns(linearDiff("same", "same")), []);
assert.equal(describeChange(runs[0], 0, 3), "Change 1 of 3, line 2 changed");
assert.equal(describeChange(runs[1], 1, 3), "Change 2 of 3, lines 4 to 5 added");
assert.equal(describeChange(runs[2], 2, 3), "Change 3 of 3, old line 5 removed");
assert.equal(
  describeChange({ start: 0, end: 3, oldFrom: 3, oldTo: 4, newFrom: 3, newTo: 5 }, 0, 1),
  "Change 1 of 1, old lines 3 to 4 changed to new lines 3 to 5",
);
// Monaco's ILineChange: an end line of 0 means that side has no lines.
assert.deepEqual(
  lineChangeRun({
    originalStartLineNumber: 3,
    originalEndLineNumber: 0,
    modifiedStartLineNumber: 4,
    modifiedEndLineNumber: 5,
  }),
  { start: 0, end: 0, oldFrom: 0, oldTo: 0, newFrom: 4, newTo: 5 },
);

console.log("linear diff tests passed");
