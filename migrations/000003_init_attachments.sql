-- 多模态附件表及消息附件元数据字段（按 user_id 强隔离）

CREATE TABLE IF NOT EXISTS attachments (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID         NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    file_name    VARCHAR(255) NOT NULL DEFAULT '',
    mime_type    VARCHAR(64)  NOT NULL,
    size_bytes   BIGINT       NOT NULL DEFAULT 0,
    storage_key  VARCHAR(512) NOT NULL,
    sha256       VARCHAR(64)  NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_attachments_user_created
    ON attachments (user_id, created_at DESC);

ALTER TABLE messages
    ADD COLUMN IF NOT EXISTS attachments JSONB NOT NULL DEFAULT '[]'::jsonb;
