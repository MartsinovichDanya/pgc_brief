-- +goose Up
-- +goose StatementBegin

-- Добавляем колонку tsvector для транскрипций
ALTER TABLE transcriptions ADD COLUMN IF NOT EXISTS text_tsv tsvector;

-- Добавляем колонку tsvector для выжимок
ALTER TABLE summaries ADD COLUMN IF NOT EXISTS text_tsv tsvector;

-- Создаём функцию для обновления tsvector
CREATE OR REPLACE FUNCTION update_transcription_tsv() RETURNS trigger AS $$
BEGIN
    NEW.text_tsv := to_tsvector('russian', COALESCE(NEW.text, ''));
RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION update_summary_tsv() RETURNS trigger AS $$
BEGIN
    NEW.text_tsv := to_tsvector('russian', COALESCE(NEW.text, ''));
RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- Триггеры для автоматического обновления
CREATE TRIGGER trg_transcription_tsv
    BEFORE INSERT OR UPDATE ON transcriptions
                         FOR EACH ROW EXECUTE FUNCTION update_transcription_tsv();

CREATE TRIGGER trg_summary_tsv
    BEFORE INSERT OR UPDATE ON summaries
                         FOR EACH ROW EXECUTE FUNCTION update_summary_tsv();

-- Заполняем tsvector для существующих записей
UPDATE transcriptions SET text_tsv = to_tsvector('russian', COALESCE(text, ''));
UPDATE summaries SET text_tsv = to_tsvector('russian', COALESCE(text, ''));

-- GIN индексы для полнотекстового поиска
CREATE INDEX IF NOT EXISTS idx_transcriptions_tsv ON transcriptions USING GIN (text_tsv);
CREATE INDEX IF NOT EXISTS idx_summaries_tsv ON summaries USING GIN (text_tsv);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_summaries_tsv;
DROP INDEX IF EXISTS idx_transcriptions_tsv;
DROP TRIGGER IF EXISTS trg_summary_tsv ON summaries;
DROP TRIGGER IF EXISTS trg_transcription_tsv ON transcriptions;
DROP FUNCTION IF EXISTS update_summary_tsv;
DROP FUNCTION IF EXISTS update_transcription_tsv;
ALTER TABLE summaries DROP COLUMN IF EXISTS text_tsv;
ALTER TABLE transcriptions DROP COLUMN IF EXISTS text_tsv;
-- +goose StatementEnd
