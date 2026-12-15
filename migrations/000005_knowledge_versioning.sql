-- 知识库版本管理与动静分层字段（支撑 MCP 按需懒沉淀 + 补丁更新自动失效）

ALTER TABLE knowledge_documents
    ADD COLUMN IF NOT EXISTS doc_type      VARCHAR(32) NOT NULL DEFAULT 'static',
    ADD COLUMN IF NOT EXISTS patch_version VARCHAR(32) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS entity_key    VARCHAR(64) NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_knowledge_docs_dynamic_entity
    ON knowledge_documents (doc_type, entity_key)
    WHERE doc_type = 'dynamic_champion' AND entity_key <> '';

CREATE INDEX IF NOT EXISTS idx_knowledge_docs_type_patch
    ON knowledge_documents (doc_type, patch_version, status);
