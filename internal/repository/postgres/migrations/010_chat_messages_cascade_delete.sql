-- +goose Up
ALTER TABLE chat_messages
    DROP CONSTRAINT IF EXISTS fk_chat_meeting,
    ADD CONSTRAINT fk_chat_meeting FOREIGN KEY (meeting_id) REFERENCES meetings (id) ON DELETE CASCADE;

-- +goose Down
ALTER TABLE chat_messages
    DROP CONSTRAINT IF EXISTS fk_chat_meeting,
    ADD CONSTRAINT fk_chat_meeting FOREIGN KEY (meeting_id) REFERENCES meetings (id) ON DELETE SET NULL;
