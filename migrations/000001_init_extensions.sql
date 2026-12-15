-- 初始化 PostgreSQL 扩展（为后续 RAG 向量检索与 UUID 主键预留）
CREATE EXTENSION IF NOT EXISTS vector;
CREATE EXTENSION IF NOT EXISTS pgcrypto;
