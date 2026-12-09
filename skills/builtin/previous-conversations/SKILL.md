---
name: previous-conversations
description: Use when the user references a previous conversation, asks you to continue earlier work, you need to look up what was discussed before, or you need the originals behind a compaction note or a trimmed tool output. Includes subagent conversations.
---

Shelley keeps every message of every conversation, including subagent conversations and messages that compaction hid. `shelley client` reads them from this server; each command prints JSON lines.

`$SHELLEY_CONVERSATION_ID` is the conversation you are in now; it is not a previous conversation.

## Search message text

```bash
shelley client search [-limit 20] TERMS...
```

Searches text, thinking, tool calls with their inputs, tool output and compaction notes in every conversation, archived and subagent ones included, best first. Every term must match; a term of three or more characters also matches as a word prefix. Each hit gives `conversation_id`, `slug`, `parent_conversation_id` (set for a subagent), `generation`, `sequence_id`, `type` and a `snippet` with matches in brackets. Hits in `$SHELLEY_CONVERSATION_ID` are this conversation's own earlier messages, which compaction may have hidden.

## Read messages

```bash
shelley client read -range FROM-TO CONVERSATION_ID
```

Prints the messages with sequence_id FROM to TO (or one, with `-range N`): text, tool calls with their inputs, and tool results with an error flag. Read around a search hit this way, and follow a compaction pointer such as `conversation_id X sequence_id 12-40` with `shelley client read -range 12-40 X`. Without `-range` it prints the whole conversation.

## List recent conversations

```bash
shelley client list [-limit 50] [-archived] [-q SLUG_TEXT]
```

## Subagents

A subagent ID, such as one shown in a `transcribed by subagent` marker, is itself a CONVERSATION_ID: use it with the commands above. `shelley client subagents CONVERSATION_ID` lists a conversation's subagents; run it again on a subagent's ID to follow nested ones.
