-- +goose Up
-- +goose StatementBegin
CREATE UNIQUE INDEX IF NOT EXISTS uq_processing_tasks_active_meeting
    ON processing_tasks (meeting_id)
    WHERE status IN ('created', 'processing', 'transcribed', 'summarized');
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS uq_processing_tasks_active_meeting;
-- +goose StatementEnd
