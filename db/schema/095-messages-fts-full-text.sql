-- Index what a message says wherever it is stored. The old triggers read
-- coalesce(user_data, llm_data), so a row with any user_data (a compaction
-- summary, for one) went unindexed unless user_data repeated the text.
--
-- messages_search_text is the one definition of a row's indexed text:
--   * llm_data: Text and Thinking (tool output included), tool names, and
--     tool inputs such as commands and paths, each input leaf capped at 4 KB;
--   * user_data: Text, Thinking, and in-place compaction notes (summary).
-- Copies a compaction carries into a new generation are not indexed; their
-- originals are.

CREATE VIEW messages_search_text AS
SELECT m.message_id, (
    SELECT group_concat(v, ' ') FROM (
        SELECT CASE WHEN t.fullkey LIKE '%.ToolInput%' THEN substr(t.value, 1, 4096) ELSE t.value END AS v
        FROM json_tree(m.llm_data) t
        WHERE t.type = 'text'
          AND length(t.value) > 0
          AND (t.key IN ('Text', 'Thinking', 'ToolName') OR t.fullkey LIKE '%.ToolInput%')
        UNION ALL
        SELECT t.value
        FROM json_tree(m.user_data) t
        WHERE t.type = 'text'
          AND length(t.value) > 0
          AND t.key IN ('Text', 'Thinking', 'summary')
    )
) AS text
FROM messages m
WHERE m.type IN ('user', 'agent', 'inplacecompaction')
  AND json_extract(coalesce(m.user_data, '{}'), '$.compaction_carried') IS NOT 'true';

DROP TRIGGER messages_fts_ai;
DROP TRIGGER messages_fts_ad;
DROP TRIGGER messages_fts_au;

DELETE FROM messages_fts;
INSERT INTO messages_fts(rowid, text)
SELECT m.rowid, v.text FROM messages_search_text v JOIN messages m ON m.message_id = v.message_id;

CREATE TRIGGER messages_fts_ai AFTER INSERT ON messages BEGIN
    INSERT INTO messages_fts(rowid, text)
    SELECT new.rowid, text FROM messages_search_text WHERE message_id = new.message_id;
END;

CREATE TRIGGER messages_fts_ad AFTER DELETE ON messages BEGIN
    DELETE FROM messages_fts WHERE rowid = old.rowid;
END;

CREATE TRIGGER messages_fts_au AFTER UPDATE OF type, llm_data, user_data ON messages BEGIN
    DELETE FROM messages_fts WHERE rowid = old.rowid;
    INSERT INTO messages_fts(rowid, text)
    SELECT new.rowid, text FROM messages_search_text WHERE message_id = new.message_id;
END;
