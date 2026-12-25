-- name: CreateStylistConversation :one
INSERT INTO stylist_conversations (user_id, title)
VALUES (@user_id, @title)
RETURNING *;

-- name: GetStylistConversation :one
SELECT * FROM stylist_conversations WHERE id = @id AND user_id = @user_id;

-- name: LatestStylistConversation :one
SELECT * FROM stylist_conversations
WHERE user_id = @user_id
ORDER BY updated_at DESC, id DESC
LIMIT 1;

-- name: ListStylistConversations :many
SELECT * FROM stylist_conversations c
WHERE c.user_id = @user_id
  AND (
    sqlc.narg(pattern)::text IS NULL
    OR c.title ILIKE sqlc.narg(pattern)::text
    OR EXISTS (
        SELECT 1 FROM stylist_messages m, jsonb_array_elements(m.parts) p
        WHERE m.conversation_id = c.id
          AND m.user_id = @user_id
          AND p->>'kind' = 'prose'
          AND p->>'text' ILIKE sqlc.narg(pattern)::text
    )
  )
ORDER BY c.updated_at DESC, c.id DESC
LIMIT @row_limit;

-- name: RenameStylistConversation :one
UPDATE stylist_conversations SET title = @title
WHERE id = @id AND user_id = @user_id
RETURNING *;

-- name: DeleteStylistConversation :execrows
DELETE FROM stylist_conversations WHERE id = @id AND user_id = @user_id;

-- name: AddStylistMessage :one
WITH conversation AS (
    UPDATE stylist_conversations SET updated_at = now()
    WHERE stylist_conversations.id = @conversation_id AND stylist_conversations.user_id = @user_id
    RETURNING stylist_conversations.id, stylist_conversations.user_id
)
INSERT INTO stylist_messages (conversation_id, user_id, role, parts)
SELECT conversation.id, conversation.user_id, @role, @parts
FROM conversation
RETURNING *;

-- name: ListStylistMessages :many
SELECT * FROM (
    SELECT * FROM stylist_messages m
    WHERE m.conversation_id = @conversation_id AND m.user_id = @user_id
    ORDER BY m.created_at DESC, m.id DESC
    LIMIT @row_limit
) recent
ORDER BY recent.created_at, recent.id;
