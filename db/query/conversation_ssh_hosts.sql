-- name: GetConversationSSHHost :one
-- The SSH host conversation_id works on: its own row, or its root's.
WITH RECURSIVE up(id, parent) AS (
  SELECT c.conversation_id, c.parent_conversation_id FROM conversations c WHERE c.conversation_id = sqlc.arg(conversation_id)
  UNION ALL
  SELECT c.conversation_id, c.parent_conversation_id FROM up CROSS JOIN conversations c ON c.conversation_id = up.parent
)
SELECT h.conversation_id, h.host, h.host_dir, h.created_at
FROM up CROSS JOIN conversation_ssh_hosts h ON h.conversation_id = up.id
LIMIT 1;

-- name: SetConversationSSHHost :exec
INSERT INTO conversation_ssh_hosts (conversation_id, host, host_dir)
VALUES (?, ?, ?)
ON CONFLICT (conversation_id) DO UPDATE SET host = excluded.host, host_dir = excluded.host_dir;

-- name: DeleteConversationSSHHost :exec
DELETE FROM conversation_ssh_hosts WHERE conversation_id = ?;

-- name: ListConversationSSHHosts :many
-- Every conversation working on an SSH host, subagents included, with it.
WITH RECURSIVE tree(id, host) AS (
  SELECT conversation_id, host FROM conversation_ssh_hosts
  UNION ALL
  SELECT c.conversation_id, tree.host FROM tree CROSS JOIN conversations c ON c.parent_conversation_id = tree.id
)
SELECT CAST(id AS TEXT) AS conversation_id, CAST(host AS TEXT) AS host FROM tree;

-- name: ListConversationTree :many
-- conversation_id and its subagents, at any depth.
WITH RECURSIVE tree(id) AS (
  SELECT c.conversation_id FROM conversations c WHERE c.conversation_id = sqlc.arg(conversation_id)
  UNION ALL
  SELECT c.conversation_id FROM tree CROSS JOIN conversations c ON c.parent_conversation_id = tree.id
)
SELECT CAST(id AS TEXT) AS conversation_id FROM tree;
