-- +goose Up
-- +goose StatementBegin
CREATE TABLE stylist_conversations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    title TEXT NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 80),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX stylist_conversations_user_updated_idx ON stylist_conversations (user_id, updated_at DESC);

-- user_id is denormalised from the conversation so RLS can check rows without a join.
CREATE TABLE stylist_messages (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id UUID NOT NULL REFERENCES stylist_conversations (id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
    parts JSONB NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(parts) = 'array'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX stylist_messages_conversation_idx ON stylist_messages (conversation_id, created_at);

ALTER TABLE stylist_conversations ENABLE ROW LEVEL SECURITY;
ALTER TABLE stylist_conversations FORCE ROW LEVEL SECURITY;
CREATE POLICY stylist_conversations_owner ON stylist_conversations USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON stylist_conversations TO gothreads_app_user;

ALTER TABLE stylist_messages ENABLE ROW LEVEL SECURITY;
ALTER TABLE stylist_messages FORCE ROW LEVEL SECURITY;
CREATE POLICY stylist_messages_owner ON stylist_messages USING (user_id = app_current_user_id()) WITH CHECK (
    user_id = app_current_user_id()
    AND EXISTS (SELECT 1 FROM stylist_conversations c WHERE c.id = stylist_messages.conversation_id AND c.user_id = app_current_user_id())
);
GRANT SELECT, INSERT, UPDATE, DELETE ON stylist_messages TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS stylist_messages;
DROP TABLE IF EXISTS stylist_conversations;
-- +goose StatementEnd
