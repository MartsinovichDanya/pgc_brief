-- +goose Up
-- +goose StatementBegin
ALTER TABLE meetings
    ADD COLUMN IF NOT EXISTS title TEXT NOT NULL DEFAULT '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE meetings
DROP COLUMN IF EXISTS title;
-- +goose StatementEnd
