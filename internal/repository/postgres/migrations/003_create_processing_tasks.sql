-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS processing_tasks (
                                                id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    meeting_id UUID NOT NULL,
    status     TEXT NOT NULL DEFAULT 'created',
    error      TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT fk_tasks_meeting FOREIGN KEY (meeting_id) REFERENCES meetings (id) ON DELETE CASCADE
    );

CREATE INDEX IF NOT EXISTS idx_tasks_meeting_id ON processing_tasks (meeting_id);
CREATE INDEX IF NOT EXISTS idx_tasks_status ON processing_tasks (status);
CREATE INDEX IF NOT EXISTS idx_tasks_status_created ON processing_tasks (status, created_at);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_tasks_status_created;
DROP INDEX IF EXISTS idx_tasks_status;
DROP INDEX IF EXISTS idx_tasks_meeting_id;
DROP TABLE IF EXISTS processing_tasks;
-- +goose StatementEnd
