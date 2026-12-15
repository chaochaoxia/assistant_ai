-- 000006_rbac_and_hybrid_rag.sql
-- 1. 用户表新增 RBAC 角色字段（user / admin），隔离公共知识库管理与版本同步等敏感接口
-- 2. 启用 pg_trgm 扩展并为 knowledge_chunks 建立三元组 GIN 索引，支撑 pgvector + 关键词 RRF 混合检索

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS role VARCHAR(32) NOT NULL DEFAULT 'user';

CREATE INDEX IF NOT EXISTS idx_users_role ON users (role);

-- 若存在本地调试默认访客账号，赋予 admin 角色便于 auth.enabled=false 时免鉴权调试管理接口
UPDATE users
SET role = 'admin'
WHERE id = '00000000-0000-0000-0000-000000000001'
  AND role = 'user';

-- 启用 PostgreSQL 内置三元组扩展，提升中文专有名词（海克斯名/英雄名）字面召回
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE INDEX IF NOT EXISTS idx_knowledge_chunks_text_trgm
    ON knowledge_chunks
    USING gin ((heading || ' ' || content) gin_trgm_ops);
