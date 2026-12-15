-- RAG 知识库文档主表与向量分块表（基于 pgvector 0.8.0 halfvec(2048) + HNSW 余弦索引）

CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE IF NOT EXISTS knowledge_documents (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID         REFERENCES users (id) ON DELETE CASCADE,
    visibility   VARCHAR(16)  NOT NULL DEFAULT 'private', -- public | private
    title        VARCHAR(255) NOT NULL,
    source       VARCHAR(255) NOT NULL DEFAULT '',
    content_hash VARCHAR(64)  NOT NULL DEFAULT '',
    chunk_count  INT          NOT NULL DEFAULT 0,
    status       VARCHAR(32)  NOT NULL DEFAULT 'indexing', -- indexing | ready | failed
    error_msg    TEXT         NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_knowledge_docs_visibility_user
    ON knowledge_documents (visibility, user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS knowledge_chunks (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    document_id UUID          NOT NULL REFERENCES knowledge_documents (id) ON DELETE CASCADE,
    user_id     UUID,
    visibility  VARCHAR(16)   NOT NULL DEFAULT 'private',
    chunk_index INT           NOT NULL DEFAULT 0,
    heading     VARCHAR(255)  NOT NULL DEFAULT '',
    content     TEXT          NOT NULL,
    embedding   halfvec(2048) NOT NULL,
    metadata    JSONB         NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_knowledge_chunks_doc
    ON knowledge_chunks (document_id, chunk_index ASC);

CREATE INDEX IF NOT EXISTS idx_knowledge_chunks_visibility_user
    ON knowledge_chunks (visibility, user_id);

CREATE INDEX IF NOT EXISTS idx_knowledge_chunks_embedding_hnsw
    ON knowledge_chunks USING hnsw (embedding halfvec_cosine_ops);
