-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS transcriptions (
                                              id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    meeting_id UUID NOT NULL,
    text       TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT fk_transcriptions_meeting FOREIGN KEY (meeting_id) REFERENCES meetings (id) ON DELETE CASCADE,
    CONSTRAINT uq_transcriptions_meeting UNIQUE (meeting_id)
    );

CREATE INDEX IF NOT EXISTS idx_transcriptions_meeting_id ON transcriptions (meeting_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_transcriptions_meeting_id;
DROP TABLE IF EXISTS transcriptions;
-- +goose StatementEnd
