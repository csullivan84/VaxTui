// Run with: tsx src/vue/components/terminalInput.test.ts
import { MAX_INPUT, splitInput } from "./terminalInput";

let failed = 0;
function assert(cond: boolean, msg: string) {
  if (!cond) {
    failed++;
    console.error(`FAIL: ${msg}`);
  }
}

const messageBytes = (data: string) =>
  new TextEncoder().encode(JSON.stringify({ type: "input", data })).length;

// Short input goes out as is.
const short = splitInput("ls\r");
assert(short.length === 1 && short[0] === "ls\r", "short input is one piece");

// A long paste splits into messages the server takes. Control characters are
// the worst case: each one is a \uXXXX escape.
const paste = "\u0001".repeat(MAX_INPUT * 2 + 1);
const pieces = splitInput(paste);
assert(pieces.length === 3, `long paste splits into 3 pieces, got ${pieces.length}`);
assert(pieces.join("") === paste, "long paste pieces rejoin to the paste");
assert(
  pieces.every((p) => messageBytes(p) <= 32 << 10),
  "every piece fits a 32 KiB message",
);

// A character is never split: in unicode mode a pair is one code point, so
// only a lone half matches \p{Surrogate}.
const emoji = "a" + "😀".repeat(MAX_INPUT);
const emojiPieces = splitInput(emoji);
assert(emojiPieces.join("") === emoji, "emoji paste pieces rejoin");
assert(!emojiPieces.some((p) => /\p{Surrogate}/u.test(p)), "no piece holds half a surrogate pair");

if (failed > 0) {
  console.error(`terminalInput: ${failed} failed`);
  process.exit(1);
}
console.log("terminalInput: all passed");
