<div align="center">

# 🏗️ Technical Architecture & Implementation Guide

**Hextech ARAM 4.0 AI Assistant — System Architecture, Eino Orchestration, Hybrid RAG & MCP**

[简体中文](./ARCHITECTURE.md) | **English**

[🏠 Back to README](../README_EN.md) · [📖 Product Spec (PRD)](./PRODUCT_EN.md)

</div>

---

## 1. Layered System Architecture

The backend follows a clean layered Go architecture, the frontend is a responsive React 19 SPA built with Vite, and the live patch data collector runs as a decoupled Go MCP Server over Streamable HTTP:

```mermaid
flowchart LR
    subgraph Web["Frontend (React 19 + TS + Tailwind v4)"]
        Views["Chat / Guide / AugmentPick / Modals"]
        Catalog["CatalogIndex Entity Tokenizer & Icon Pills"]
        Compress["Client-Side Canvas Image Compressor"]
    end

    subgraph HTTP["API Gateway (Gin)"]
        MW["RequestID / ZapLogger / Recovery / CORS"]
        AuthMW["JWTAuth + RBAC (user/admin)"]
        LimitMW["Redis Lua Rate Limit & Daily Quotas"]
        Handlers["Chat / Guide / Knowledge / File / Asset / Auth"]
    end

    subgraph Service["Business & AI Orchestration (Eino)"]
        Guard["InputGuard (L1 Rules + L2 Fast LLM)"]
        Opt["QueryOptimizer (Dictionary + Semantic Rewrite)"]
        Pool["Dual-Engine Pool (Chase-Spark / Chase-Nova)"]
        ToolRun["Eino Lazy ToolRunner"]
        Sync["DynamicSyncer (Cache-Aside + PatchWatcher)"]
        Ret["HybridRetriever (pgvector + pg_trgm RRF)"]
    end

    subgraph Infra["Infrastructure & Live Data"]
        PG[("PostgreSQL 16\npgvector + pg_trgm")]
        RD[("Redis 7")]
        MCP["cmd/mcp-arammayhem\n(Streamable HTTP :8081)"]
        Disk["LocalStorage (7d TTL)"]
    end

    Web -->|REST / SSE| MW --> AuthMW --> LimitMW --> Handlers
    Handlers --> Guard --> Opt --> Pool
    Pool <--> ToolRun <--> MCP
    Pool <--> Ret <--> PG
    Sync <--> MCP
    Sync --> PG
    LimitMW <--> RD
    MCP <--> RD
    Handlers <--> Disk
```

---

## 2. AI Orchestration & Opaque Dual-Engine Routing

### 2.1 Multi-Provider Model Factory (`internal/ai/llm`)

Built on **CloudWeGo Eino** (`eino-ext/components/model/openai`), `internal/ai/llm/chat_model.go` unifies OpenAI-compatible providers while handling provider-specific nuances transparently:

- **Unified Thinking-Off Controls**: Prevents slow chain-of-thought reasoning from bloating latency or corrupting structured JSON / SSE streams:
  - DeepSeek endpoints receive `ExtraFields: {"thinking": {"type": "disabled"}}` with `max_tokens` clamped to `<= 8192`;
  - Qwen endpoints receive `ExtraFields: {"enable_thinking": false}`.
- **Strict JSON Mode**: Champion guides, augment multi-pick, and fast pre-processing models enable `response_format: {"type": "json_object"}` via `llm.WithJSONObjectFormat()` at low temperature (`<= 0.35`).
- **Key Isolation Guard**: `belongsToOtherProvider` in `internal/config/config.go` guarantees API keys never bleed across provider configurations.

### 2.2 End-to-End Opaque Engine Aliasing (`Chase-Spark` / `Chase-Nova`)

Underlying model vendors and raw model identifiers are completely isolated behind `internal/config/config.go` and `internal/service/chat_service.go`:

- `GET /api/v1/models` exposes only opaque engine entries (`chase-spark` / `Chase-Spark` and `chase-nova` / `Chase-Nova`), `supports_vision`, and human-friendly descriptions—zero vendor fields.
- Incoming chat requests pass `model: "chase-spark"` or `"chase-nova"` to `ChatService.selectChatTarget`:
  1. **Text turns**: Routed to the selected engine's `ChatModel` and its dedicated MCP `ToolRunner`;
  2. **Multimodal image turns**: Honors the user's selected vision-capable engine (both support native vision), falling back to `vision_llm` (`Chase-Spark`) if omitted or if a text-only model is configured;
  3. **Guides & Augment Multi-Pick (text & screenshot)**: Default to `guide_llm` / `vision_llm` (`Chase-Spark`).
- HTTP responses, SSE `done` events, persisted `messages.model`, and `GET /conversations/:id/messages` (including legacy database rows) are all normalized to opaque IDs.

### 2.3 Modular YAML Prompt Registry (`prompts/` + `internal/ai/prompt`)

System prompts and task templates (`aram_chat`, `champion_guide`, `augment_pick`, `input_guard`, `query_optimizer`) live in versioned YAML files loaded by `prompt.Registry`, dynamically injecting `chat_history` and `reference_data` via Eino `schema.MessagesPlaceholder`.

---

## 3. Dual Pre-Processing Interceptor Pipeline

Every AI endpoint passes through two pre-processing interceptors before invoking the main engine:

1. **Interceptor 1 — `InputGuard` (Safety & LoL Domain Guardrail)**:
   - **L1 Deterministic Layer**: Sub-millisecond check against `configs/blocked_words.txt` (prohibited terms & prompt-injection signatures) plus a dynamic whitelist (173 champions merged from the live asset catalog + augment/item dictionary) for zero-LLM fast-path pass-through;
   - **L2 Fast-LLM Fallback**: Only ambiguous non-whitelisted queries hit `fast_llm` (`temperature: 0.1`, JSON mode, thinking disabled) to verify LoL/ARAM domain relevance; off-topic requests are rejected with error code `40002`. Image-bearing turns allow empty/short prompts while still enforcing safety checks.
2. **Interceptor 2 — `QueryOptimizer` (Alias Normalization & Slot Extraction)**:
   - Normalizes community slang and typos using `configs/lol_dictionary.yaml`;
   - Applies lightweight `fast_llm` rewriting and slot extraction (champion, band, augment candidates), degrading gracefully to pure dictionary normalization on timeout.

---

## 4. Hybrid RAG & Versioned Live MCP Loop

```mermaid
sequenceDiagram
    participant User as Client / UI
    participant Svc as GuideService / ChatService
    participant Sync as DynamicSyncer
    participant PG as PostgreSQL (pgvector + pg_trgm)
    participant MCP as Go MCP Server (:8081)
    participant Redis as Redis 7

    User->>Svc: Champion Guide / Live Chat Request
    Svc->>Sync: EnsureChampionKnowledge(champion)
    Sync->>MCP: get_latest_patch()
    MCP->>Redis: Read Patch Cache (TTL 30m)
    MCP-->>Sync: Return active_patch (e.g. 26.24)
    Sync->>PG: Check ready doc for (entity_key, patch_version)
    alt Cache Hit in Local PG
        PG-->>Sync: Hit (0 remote fetches)
    else Cache Miss or Patch Updated
        Sync->>MCP: get_champion_build(champion)
        MCP->>Redis: Read/Write Patch-Scoped Cache (TTL 12h)
        MCP-->>Sync: Live Win Rate, Augments & Builds
        Sync->>PG: Chunk + 2048-d Embedding Insert (status=ready)
        Sync->>PG: Mark Previous Patch Docs as stale
    end
    Svc->>PG: HybridSearch (pgvector Cosine + pg_trgm RRF)
    PG-->>Svc: Top-K Grounded Context (reference_data)
    Svc-->>User: Streamed Visual Guide / Chat Reply
```

### 4.1 Layered Knowledge Architecture

- **Static Base KB (`doc_type = 'static'`)**: `knowledge/lol_aram_hextech_4_0.md` stores evergreen 4.0 rules, augment mechanics, and aliases, split hierarchically by Markdown `## / ###` headings (max 800 chars/chunk) via `cmd/ingest`.
- **Dynamic Patch Champion KB (`doc_type = 'dynamic_champion'`)**: Hydrated on-demand via `DynamicSyncer` (Cache-Aside) into `pgvector`. A background `PatchWatcher` monitors patch transitions and automatically marks outdated champion documents as `stale` so retrieval never serves stale patch builds.
- **Private User Notes (`visibility = 'private'`)**: Scoped strictly by `(visibility = 'public' OR user_id = ?)`.

### 4.2 Hybrid RRF Retrieval (`internal/ai/rag/retriever.go`)

Pure vector similarity occasionally misses exact game terminology (proper nouns for augments/items). `migrations/000006_rbac_and_hybrid_rag.sql` adds `pg_trgm` GIN indexes so retrieval runs two parallel legs:

1. **Semantic Leg**: 2048-dimensional `pgvector` cosine similarity search;
2. **Lexical Leg**: `pg_trgm` `word_similarity` over `heading + content`;
3. **Reciprocal Rank Fusion (RRF)**: Fuses both rankings with score thresholding to maximize precision on niche augments and items.

### 4.3 Standalone Go MCP Server & Lazy Reconnect (`cmd/mcp-arammayhem`)

- Built with `mark3labs/mcp-go` over Streamable HTTP (`127.0.0.1:8081/mcp`), exposing 5 tools:
  - `get_latest_patch`
  - `get_champion_tier_list`
  - `get_champion_build`
  - `search_augments` (includes `CleanMarkup` to strip Riot XML tags like `<shield>` / `<magicDamage>`)
  - `search_augment_combos`
- `internal/ai/tool/mcp_client.go` wraps the Eino MCP Client with **lazy reconnection + Ping health checks**, allowing the MCP server to restart independently without restarting the main backend.

---

## 5. Multimodal Vision & Structured JSON Resilience

### 5.1 Cost-Efficient Multimodal Memory

- **Client Compression**: `web/src/lib/imageUpload.ts` uses HTML5 Canvas to downscale and compress oversized screenshots (≤ 5MB) before upload.
- **7-Day Automatic Expiration**: `uploads/` (abstracted via `Storage` interface for future OSS/S3 migration) and `attachments` rows are cleaned every 6 hours by a background worker to drop files older than 7 days.
- **Current-Turn-Only Image Injection**: Only images uploaded on the **current turn** are encoded as Base64 into Eino `UserInputMultiContent`. Historical turns load text summaries via `memory.BuildHistory` (plus a lightweight `[User previously uploaded N screenshot(s)]` marker), keeping follow-up chats coherent at minimal token cost.

### 5.2 Resilient JSON Parsing & Silent Retry

To eliminate empty cards or schema-drift failures on structured guide endpoints:

1. **Flexible Unmarshaling** (`internal/ai/prompt/types.go`): Custom `UnmarshalJSON` on `PriorityAugmentTiers` and `ChampionBuilds` handles both object and array model outputs;
2. **Multi-Stage Extraction & Repair**: Strips Markdown fences → extracts first top-level JSON object → unwraps single-key wrapper objects → repairs trailing commas;
3. **Semantic Validation (`Validatable`)**: Rejects hollow payloads (e.g., empty `champion_name` or empty `best_pick`);
4. **Silent Stream Retry**: `GuideService` / `GuideHandler` performs 1 transparent retry on parse/validation errors (skipped when `finish_reason == "length"`).

---

## 6. Database Schema

Managed across 6 incremental PostgreSQL migrations (`migrations/000001` – `000006`) on PostgreSQL 16 + `pgvector` + `pg_trgm`:

```mermaid
erDiagram
    users ||--o{ conversations : owns
    users ||--o{ messages : owns
    users ||--o{ attachments : uploads
    users ||--o{ knowledge_documents : owns
    conversations ||--o{ messages : contains
    knowledge_documents ||--o{ knowledge_chunks : splits_into

    users {
        uuid id PK
        varchar username UK
        varchar password_hash
        varchar nickname
        varchar role "user | admin"
    }
    conversations {
        uuid id PK
        uuid user_id FK
        varchar title
        varchar scene "chat | champion_guide | augment_pick"
        varchar champion
        jsonb metadata
    }
    messages {
        uuid id PK
        uuid conversation_id FK
        uuid user_id FK
        varchar role "user | assistant"
        text content
        jsonb structured_data
        jsonb attachments
        varchar model "chase-spark | chase-nova"
        int total_tokens
    }
    attachments {
        uuid id PK
        uuid user_id FK
        varchar storage_driver "local | oss"
        varchar storage_key
        varchar mime_type
        bigint file_size
        timestamp created_at
    }
    knowledge_documents {
        uuid id PK
        uuid user_id FK
        varchar visibility "public | private"
        varchar doc_type "static | dynamic_champion | user_note"
        varchar entity_key
        varchar patch_version
        varchar status "ready | stale"
    }
    knowledge_chunks {
        uuid id PK
        uuid document_id FK
        varchar heading
        text content
        vector embedding "2048 dims"
    }
```

---

## 7. Frontend Icon Rendering & Cross-Device Engineering

- **Entity Tokenizer & Inline Badges** (`web/src/lib/catalog.ts`, `web/src/components/RichMarkdown.tsx`): Loads `GET /api/v1/assets/catalog` (173 champions, 298 augments, 200 items, 8 bands) on boot and transforms entity mentions in Markdown text nodes into interactive icon pills (`InlineEntityPill`).
- **Viewport-Clamped Portal Tooltips** (`web/src/components/HoverTooltip.tsx`): Renders into `document.body` with `position: fixed` boundary clamping so overflow containers never clip tooltips; supports both desktop hover and touch-screen tap toggling.
- **Responsive Multi-Device Ergonomics**:
  - `100dvh`, `viewport-fit=cover`, and `.safe-top` / `.safe-bottom` insets for notched/Dynamic Island phones;
  - Mobile bottom tab bar (`< 768px`) and slide-over chat history drawer (`< 1024px`);
  - `16px` mobile inputs to avoid iOS auto-zoom, horizontal scroll wrappers for Markdown tables, and CSS-kept-alive tabs + `sessionStorage` caching so switching tabs never drops generated guide cards or active streams.

---

## 8. Security, Rate Limiting & Observability

- **JWT & RBAC**: HS256 JWT tokens carry `role` claims (`admin` required for `POST /knowledge/sync-patch` and public KB ingestion), with an `auth.enabled` switch for local development.
- **Atomic Redis Lua Rate Limiting & Quotas**: Enforces global RPM (`60`), AI RPM (`20`), daily AI quota (`200`), and daily upload quota (`50`), failing open gracefully if Redis is temporarily unreachable.
- **Structured Observability**: Injects `X-Request-ID` and `user_id` into Zap logs; tracks per-request latency, token usage, and final summaries (no noisy per-token delta logs), alongside live `/healthz` probes for PostgreSQL, Redis, and MCP.
