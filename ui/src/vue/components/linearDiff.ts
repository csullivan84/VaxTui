export interface LinearDiffEdit {
  kind: "context" | "added" | "removed";
  text: string;
}

/** Myers line diff. Produces a minimal edit script without quadratic memory. */
export function linearDiff(oldContent: string, newContent: string): LinearDiffEdit[] {
  const before = oldContent.split("\n");
  const after = newContent.split("\n");
  const max = before.length + after.length;
  const trace: Array<Map<number, number>> = [];
  const furthest = new Map<number, number>([[1, 0]]);

  for (let distance = 0; distance <= max; distance++) {
    trace.push(new Map(furthest));
    for (let diagonal = -distance; diagonal <= distance; diagonal += 2) {
      const down = furthest.get(diagonal + 1) ?? Number.NEGATIVE_INFINITY;
      const right = furthest.get(diagonal - 1) ?? Number.NEGATIVE_INFINITY;
      let x = diagonal === -distance || (diagonal !== distance && right < down) ? down : right + 1;
      if (!Number.isFinite(x)) x = 0;
      let y = x - diagonal;
      while (x < before.length && y < after.length && before[x] === after[y]) {
        x++;
        y++;
      }
      furthest.set(diagonal, x);
      if (x >= before.length && y >= after.length) {
        return backtrack(trace, before, after, distance);
      }
    }
  }
  throw new Error("Unable to compute line diff");
}

function backtrack(
  trace: Array<Map<number, number>>,
  before: string[],
  after: string[],
  finalDistance: number,
): LinearDiffEdit[] {
  let x = before.length;
  let y = after.length;
  const edits: LinearDiffEdit[] = [];

  for (let distance = finalDistance; distance >= 0; distance--) {
    const furthest = trace[distance];
    const diagonal = x - y;
    const down = furthest.get(diagonal + 1) ?? Number.NEGATIVE_INFINITY;
    const right = furthest.get(diagonal - 1) ?? Number.NEGATIVE_INFINITY;
    const previousDiagonal =
      diagonal === -distance || (diagonal !== distance && right < down)
        ? diagonal + 1
        : diagonal - 1;
    const previousX = furthest.get(previousDiagonal) ?? 0;
    const previousY = previousX - previousDiagonal;

    while (x > previousX && y > previousY) {
      edits.push({ kind: "context", text: before[x - 1] });
      x--;
      y--;
    }
    if (distance === 0) break;
    if (x === previousX) {
      edits.push({ kind: "added", text: after[y - 1] });
      y--;
    } else {
      edits.push({ kind: "removed", text: before[x - 1] });
      x--;
    }
  }
  return edits.reverse();
}

/** A run of consecutive added or removed rows: its row indexes (inclusive)
 *  and its old and new line numbers. A side with no lines has 0 for both. */
export interface ChangeRun {
  start: number;
  end: number;
  oldFrom: number;
  oldTo: number;
  newFrom: number;
  newTo: number;
}

export function changeRuns(edits: readonly LinearDiffEdit[]): ChangeRun[] {
  const runs: ChangeRun[] = [];
  let oldLine = 0;
  let newLine = 0;
  let run: ChangeRun | null = null;
  edits.forEach((edit, row) => {
    if (edit.kind !== "added") oldLine++;
    if (edit.kind !== "removed") newLine++;
    if (edit.kind === "context") {
      run = null;
      return;
    }
    if (!run) {
      run = { start: row, end: row, oldFrom: 0, oldTo: 0, newFrom: 0, newTo: 0 };
      runs.push(run);
    }
    run.end = row;
    if (edit.kind === "removed") {
      run.oldFrom ||= oldLine;
      run.oldTo = oldLine;
    } else {
      run.newFrom ||= newLine;
      run.newTo = newLine;
    }
  });
  return runs;
}

/** The same shape from a Monaco diff editor's ILineChange (an end line of 0
 *  means that side has no lines). Row indexes do not apply. */
export function lineChangeRun(change: {
  originalStartLineNumber: number;
  originalEndLineNumber: number;
  modifiedStartLineNumber: number;
  modifiedEndLineNumber: number;
}): ChangeRun {
  const removed = change.originalEndLineNumber > 0;
  const added = change.modifiedEndLineNumber > 0;
  return {
    start: 0,
    end: 0,
    oldFrom: removed ? change.originalStartLineNumber : 0,
    oldTo: removed ? change.originalEndLineNumber : 0,
    newFrom: added ? change.modifiedStartLineNumber : 0,
    newTo: added ? change.modifiedEndLineNumber : 0,
  };
}

function lines(from: number, to: number): string {
  return from === to ? `line ${from}` : `lines ${from} to ${to}`;
}

/** One sentence for VoiceOver, e.g. "Change 2 of 7, lines 40 to 45 added". */
export function describeChange(run: ChangeRun, index: number, total: number): string {
  const where = `Change ${index + 1} of ${total}`;
  if (!run.oldTo) return `${where}, ${lines(run.newFrom, run.newTo)} added`;
  if (!run.newTo) return `${where}, old ${lines(run.oldFrom, run.oldTo)} removed`;
  if (run.oldFrom === run.newFrom && run.oldTo === run.newTo) {
    return `${where}, ${lines(run.newFrom, run.newTo)} changed`;
  }
  return `${where}, old ${lines(run.oldFrom, run.oldTo)} changed to new ${lines(run.newFrom, run.newTo)}`;
}
