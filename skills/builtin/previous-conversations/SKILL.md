---
name: previous-conversations
description: Use when the user references a previous conversation, asks you to continue earlier work, you need to look up what was discussed before, or you need the originals behind a compaction note or a trimmed tool output. Includes subagent conversations.
---

Shelley keeps every message of every conversation, including subagent conversations and messages that compaction hid, in the SQLite database at `$SHELLEY_DB`.

`$SHELLEY_CONVERSATION_ID` is the conversation you are in now. The list query excludes it; it is not a previous conversation.

## Search message text

Full-text search over every conversation's messages: text, thinking, tool calls with their inputs, tool output, and compaction notes. Results are ranked and give each hit's conversation, generation and sequence_id; read around a hit with the range query below. Hits in `$SHELLEY_CONVERSATION_ID` are this conversation's own earlier messages, which compaction may have hidden. Quote terms that hold punctuation (`"go test"`, `"compact_in_place"`); the query syntax is SQLite FTS5.

```bash
sqlite3 "$SHELLEY_DB" <<'SQL'
SELECT m.conversation_id, c.slug, m.generation, m.sequence_id, snippet(messages_fts, 0, '[', ']', '…', 16)
FROM messages_fts
JOIN messages AS m ON m.rowid = messages_fts.rowid
JOIN conversations AS c ON c.conversation_id = m.conversation_id
WHERE messages_fts MATCH 'SEARCH TERMS'
ORDER BY rank LIMIT 20;
SQL
```

## Read a range of messages verbatim

Replace CONVERSATION_ID, FROM and TO. This is how to follow a compaction pointer such as `conversation_id X sequence_id 12-40`: it returns text, tool calls and full tool output.

```bash
sqlite3 "$SHELLEY_DB" <<'SQL'
SELECT m.sequence_id, m.generation, m.type,
  CASE json_extract(c.value, '$.Type')
    WHEN 2 THEN json_extract(c.value, '$.Text')
    WHEN 5 THEN 'tool_use ' || json_extract(c.value, '$.ToolName') || ' ' || json_extract(c.value, '$.ToolInput')
    WHEN 6 THEN 'tool_result ' || (SELECT group_concat(json_extract(r.value, '$.Text'), char(10)) FROM json_each(c.value, '$.ToolResult') AS r)
  END
FROM messages AS m, json_each(m.llm_data, '$.Content') AS c
WHERE m.conversation_id = 'CONVERSATION_ID' AND m.sequence_id BETWEEN FROM AND TO
  AND m.type IN ('user', 'agent') AND json_extract(c.value, '$.Type') IN (2, 5, 6)
ORDER BY m.sequence_id, CAST(c.key AS INTEGER);
SQL
```

## List recent conversations

```bash
sqlite3 "$SHELLEY_DB" "SELECT conversation_id, slug, parent_conversation_id, json_extract(conversation_options, '$.kind') AS kind, datetime(created_at, 'localtime') as created, datetime(updated_at, 'localtime') as updated FROM conversations WHERE conversation_id != '$SHELLEY_CONVERSATION_ID' ORDER BY updated_at DESC LIMIT 20;"
```

## Skim a conversation

The text of each message, cut to 500 characters, with its sequence_id. Replace CONVERSATION_ID with the actual ID:

```bash
sqlite3 "$SHELLEY_DB" "SELECT m.sequence_id, CASE m.type WHEN 'user' THEN 'User' ELSE 'Agent' END, substr(json_extract(content.value, '$.Text'), 1, 500) FROM messages AS m, json_each(m.llm_data, '$.Content') AS content WHERE m.conversation_id='CONVERSATION_ID' AND m.type IN ('user', 'agent') AND json_extract(content.value, '$.Type') = 2 AND trim(COALESCE(json_extract(content.value, '$.Text'), '')) != '' ORDER BY m.sequence_id, CAST(content.key AS INTEGER);"
```

## Get a conversation's subagents

A subagent ID, such as one shown in a `transcribed by subagent` marker, is itself a CONVERSATION_ID. Use it directly with the queries above.

To discover child IDs from a parent, replace PARENT_CONVERSATION_ID below. Shelley links child conversations—including ordinary subagents and specialized workers—through `parent_conversation_id`; `kind` and `archived` help distinguish them.

```bash
sqlite3 "$SHELLEY_DB" "SELECT conversation_id, slug, json_extract(conversation_options, '$.kind') AS kind, archived, datetime(created_at, 'localtime') as created, datetime(updated_at, 'localtime') as updated FROM conversations WHERE parent_conversation_id='PARENT_CONVERSATION_ID' ORDER BY created_at;"
```

Use a returned `conversation_id` with the queries above. Repeat the child query with that ID to follow nested subagents.
