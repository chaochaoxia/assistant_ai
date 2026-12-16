<div align="center">

# ⚡ Hextech ARAM 4.0 AI Assistant

**Full-Stack AI Strategy & Real-Time Decision Assistant for League of Legends: Hextech ARAM 4.0**

*Built with Go + CloudWeGo Eino + Hybrid RAG + Real-Time MCP + Multimodal Vision + React 19*

[![Go Version](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go)](https://go.dev/)
[![Eino](https://img.shields.io/badge/AI_Framework-CloudWeGo_Eino-6C5CE7?style=flat-square)](https://github.com/cloudwego/eino)
[![React](https://img.shields.io/badge/React-19-61DAFB?style=flat-square&logo=react)](https://react.dev/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-16_+_pgvector-336791?style=flat-square&logo=postgresql)](https://www.postgresql.org/)
[![Redis](https://img.shields.io/badge/Redis-7-DC382D?style=flat-square&logo=redis)](https://redis.io/)
[![MCP](https://img.shields.io/badge/Protocol-MCP_Streamable_HTTP-0AC8B9?style=flat-square)](https://modelcontextprotocol.io/)

[简体中文](./README.md) | **English**

[📖 Product Spec (PRD)](./docs/PRODUCT_EN.md) · [🏗️ Technical Architecture](./docs/ARCHITECTURE_EN.md) · [📸 Screenshots](#-screenshots) · [🚀 Quick Start](#-quick-start) · [🔌 API Reference](#-core-api-endpoints)

</div>

---

## ✨ Overview

**Hextech ARAM 4.0 AI Assistant** (created by **Chase**) is a full-stack AI gaming copilot tailored specifically for *League of Legends: Hextech ARAM 4.0*.

Because Hextech ARAM 4.0 features hundreds of augments, complex synergy builds, bi-weekly balance patches, and razor-thin in-game selection timers, this project unifies **Real-Time Patch Data Collection (MCP) → Hybrid Vector Knowledge Base (RAG) → Multimodal Screenshot Analysis → Rich Icon-Rendered Strategy Cards** into a single cohesive workflow. The responsive web UI works seamlessly across **desktops, tablets, foldables, and iOS/Android smartphones**, helping players make optimal high-winrate or fun off-meta decisions in seconds.

---

## 📸 Screenshots

### 💬 Live Multi-Turn Chat (Inline Entity Icon Pills & Opaque Engine Switcher)
![Live Chat Workbench](./docs/images/chat-desktop.png)

### 📖 Structured Champion Guide (Tiered Priority Augments, Synergy Combos & Dual Builds)
![Champion Guide Card](./docs/images/guide-desktop.png)

### ⚡ In-Game Augment Multi-Pick (Owned Augments Multi-Select & Instant Lock Scoring)
![Augment Multi-Pick Decision](./docs/images/augment-pick-desktop.png)

### 📱 Mobile Responsive Experience (Native Bottom Tabs, Safe-Area & Slide-Over Drawer)
<p align="center">
  <img src="./docs/images/mobile-preview.png" alt="Mobile Responsive UI" width="340" />
</p>

---

## 🎯 Key Features

| Module | Capabilities |
| :--- | :--- |
| **💬 Live Multi-Turn Chat** | SSE streaming, multi-turn conversation memory, inline Markdown rendering of **champion avatars, item icons & augment badges**, screenshot upload/paste recognition, and opaque dual-engine dropdown switching (`Chase-Spark` for ultra-fast responses & `Chase-Nova` for flagship complex reasoning). |
| **📖 Structured Champion Guide** | Search champions by official name or community alias + optional 4.0 Band mechanic to generate structured cards: tiered priority augments (Prismatic / Gold / Silver), core synergy combos, and **High-Winrate + Fun Off-Meta builds**, backed by resilient JSON repair and silent retry. |
| **⚡ In-Game Augment Multi-Pick** | Make instant decisions via **screenshot-only upload** or by selecting candidate augments + searchable multi-select **Owned Augments**, combining live patch combo data to recommend the best pick, Reroll advice, per-option scoring, and follow-up items. |
| **🧠 Hybrid RAG + Dynamic MCP** | Standalone Go MCP Server fetches live patch version, win-rate tier lists, champion builds, and augment synergies; combined with `pgvector` semantic + `pg_trgm` trigram RRF hybrid search. First-time champion queries automatically hydrate `pgvector`, and patch bumps auto-expire stale entries. |
| **🛡️ Dual Pre-Processing Pipeline** | **Guard Interceptor** (blocked-word filter + champion/augment whitelist + lightweight LLM domain guardrail) & **Query Optimizer** (alias normalization, typo correction, and slot extraction). |
| **📱 Cross-Device Responsive UI** | Full mobile support: `100dvh` + `viewport-fit=cover` safe areas for notched/Dynamic Island phones, native mobile bottom tab bar, slide-over chat history drawer, touch-friendly Portal tooltips, client-side Canvas image compression (≤5MB), and 7-day automatic local image expiration. |
| **🔐 Multi-Tenant & Ops Hardening** | JWT authentication (configurable toggle), RBAC isolation (private user notes vs. admin public KB/patch sync), Redis Lua rate limiting & daily quotas, structured Zap logging, and `/healthz` dependency probes. |

---

## 🏗️ System Architecture

```mermaid
flowchart TB
    subgraph Client["Responsive Frontend (React 19 + TypeScript + Tailwind CSS v4)"]
        UI_Chat["Live Chat (SSE / Engine Dropdown / Screenshot Upload)"]
        UI_Guide["Structured Champion Guide Cards"]
        UI_Pick["Augment Multi-Pick Decision Workbench"]
        UI_Mob["Mobile Adaptation (Bottom Tabs / Drawer / Touch Tooltips)"]
    end

    subgraph Gateway["API Gateway (Gin + Zap + JWT + Redis Rate Limit)"]
        MW["RequestID → Logger/Recovery → CORS → JWT/RBAC → Redis Rate Limit & Quotas"]
    end

    subgraph Pipeline["AI Pre-Processing & Orchestration (CloudWeGo Eino)"]
        Guard["Interceptor 1: Safety & LoL Domain Guard"]
        Opt["Interceptor 2: Alias Normalization & Query Optimizer"]
        Router["Opaque Dual-Engine Router (Chase-Spark / Chase-Nova)"]
        Agent["Eino MCP ToolRunner (Lazy Reconnect & Tool Calling)"]
        JSONFix["Structured JSON Repair + Semantic Validate + Silent Retry"]
    end

    subgraph Knowledge["Data & Live Knowledge Layer"]
        PG[("PostgreSQL 16\npgvector + pg_trgm Hybrid Search")]
        Redis[("Redis 7\nRate Limit / Quotas / MCP TTL Cache")]
        MCP["Standalone Go MCP Server\n(:8081/mcp · Live Patch & Combos)"]
        FS["Local Image Storage\n(7-Day Auto Cleanup)"]
    end

    Client -->|HTTP / SSE| Gateway
    Gateway --> Guard --> Opt --> Router
    Router <--> Agent
    Router --> JSONFix
    Router <--> PG
    Agent <--> MCP
    MCP <--> Redis
    MCP -.->|"Cache-Aside Hydration & Patch Expiry"| PG
    Gateway <--> Redis
    Gateway <--> FS
```

> For deep-dive module design, sequence diagrams, database schema, and engineering trade-offs, see [**Technical Architecture (docs/ARCHITECTURE_EN.md)**](./docs/ARCHITECTURE_EN.md).

---

## 🛠️ Tech Stack

| Layer | Technologies | Role |
| :--- | :--- | :--- |
| **Backend & HTTP** | Go 1.26 · Gin 1.12 · GORM 1.31 | High-concurrency REST/SSE APIs and ORM |
| **AI Orchestration & MCP** | CloudWeGo Eino 0.9 · `mcp-go` 1.9 | ChatModel abstraction, ToolRunner, MCP Client & Server |
| **Database & Hybrid Search** | PostgreSQL 16 · `pgvector` · `pg_trgm` | Multi-tenant persistence + 2048-d vector & trigram RRF search |
| **Cache & Protection** | Redis 7 (`go-redis` v9) | Atomic Lua rate limits, daily quotas, patch-scoped MCP cache |
| **Config & Observability** | Viper · `godotenv` · Zap · Lumberjack | Layered YAML + `.env` config, structured logging & log rotation |
| **Frontend** | React 19 · TypeScript 5.8 · Vite 6 · Tailwind CSS v4 | Hextech dark-gold theme, inline entity icons, full mobile responsiveness |

---

## 📂 Project Structure

```text
assistant_ai/
├── cmd/
│   ├── server/                 # Main Go API server (HTTP / SSE / background workers)
│   ├── mcp-arammayhem/         # Standalone Go MCP Server (live patch data & combos)
│   └── ingest/                 # CLI for static Markdown KB chunking & ingestion
├── configs/
│   ├── config.yaml             # Default non-secret application config
│   ├── lol_dictionary.yaml     # Champion / augment / item / band alias dictionary
│   └── blocked_words.txt       # Safety guardrail blocked-words list
├── docs/                       # Bilingual Product & Architecture documentation
│   ├── PRODUCT.md / PRODUCT_EN.md
│   └── ARCHITECTURE.md / ARCHITECTURE_EN.md
├── internal/
│   ├── ai/
│   │   ├── agent/              # Eino ToolRunner (lazy MCP tool binding & loop)
│   │   ├── callback/           # Zap callback instrumentation (tokens & latency)
│   │   ├── guard/              # Interceptor 1: safety & domain relevance guard
│   │   ├── llm/                # OpenAI-compatible multi-provider model factory
│   │   ├── memory/             # Sliding conversation window & text-only history builder
│   │   ├── prompt/             # YAML prompt registry, multimodal builder & JSON repair
│   │   ├── rag/                # Markdown splitter, embedding, hybrid RRF & dynamic syncer
│   │   ├── rewriter/           # Interceptor 2: dictionary normalization & query rewriter
│   │   └── tool/               # Eino MCP Client wrapper with lazy reconnect
│   ├── config/                 # Config loader, dual-engine resolver & opaque alias catalog
│   ├── handler/                # Gin HTTP & SSE handlers
│   ├── mcpserver/arammayhem/   # MCP tool implementations, parsers & Riot markup cleaner
│   ├── model/                  # GORM models
│   ├── pkg/                    # auth(JWT) / cache(Redis) / database / logger / ratelimit / storage
│   ├── repo/                   # User-isolated repositories
│   ├── router/                 # Route table & middleware chain
│   └── service/                # Core services (Chat / Guide / Knowledge / File / Asset / Auth)
├── knowledge/                  # Static Hextech ARAM 4.0 rules & augment mechanics doc
├── migrations/                 # Incremental PostgreSQL migrations (000001 ~ 000006)
├── prompts/                    # Modular YAML prompt templates (chat / system / rag / agent)
├── web/                        # React 19 + Vite + Tailwind CSS v4 responsive frontend
├── docker-compose.yaml         # PostgreSQL (pgvector) + Redis 7 local stack
├── Makefile                    # Dev, test, build & ingest shortcuts
└── .env.example                # Environment variable template
```

---

## 🚀 Quick Start

### 1. Prerequisites

- **Go** `1.26+`
- **Node.js** `20+` & `npm`
- **PostgreSQL 16** (with `pgvector` and `pg_trgm` extensions)
- **Redis 7** (Docker Desktop recommended)

### 2. Configure Environment Variables

Copy the template and fill in your credentials (`.env` is gitignored):

```bash
cp .env.example .env
```

Key environment variables:

| Variable | Required | Description |
| :--- | :---: | :--- |
| `AUTH_JWT_SECRET` | Yes | JWT signing secret (32+ random characters recommended) |
| `DB_HOST` / `DB_PORT` / `DB_USER` / `DB_PASSWORD` / `DB_NAME` | Yes | PostgreSQL connection settings (default DB: `lol`) |
| `AI_DEEPSEEK_API_KEY` | Yes | API key for the fast backend engine (exposed as `Chase-Spark`) |
| `AI_QWEN_API_KEY` | Optional | API key for the flagship backend engine (exposed as `Chase-Nova`) |
| `AI_EMBEDDING_API_KEY` | Yes | Embedding model API key for RAG indexing & retrieval |
| `AUTH_ENABLED` | No | Toggle JWT authentication (`true` by default; `false` for local guest mode) |

### 3. Start Infrastructure & Run Migrations

```bash
# Start PostgreSQL (pgvector) and Redis 7 via Docker Compose
make db-up
make redis-up

# Apply SQL migrations 000001 ~ 000006
for f in migrations/*.sql; do
  psql -h localhost -U postgres -d lol -f "$f"
done

# Ingest the static Hextech ARAM 4.0 base knowledge document
make ingest
```

### 4. Launch MCP Server, Backend & Frontend

Open three terminal tabs:

```bash
# Terminal 1: Start standalone Go MCP Server (127.0.0.1:8081/mcp)
make mcp-run

# Terminal 2: Start main Go API server (0.0.0.0:8080)
make run

# Terminal 3: Start Vite frontend dev server (0.0.0.0:5173, LAN-accessible)
cd web && npm install && npm run dev
```

Access URLs:
- **Local Desktop**: `http://localhost:5173`
- **Mobile / Tablet on same LAN**: `http://<YOUR_LAN_IP>:5173` (Vite proxies `/api` and `/healthz` automatically)

### 5. Tests & Production Build

```bash
# Run all Go unit tests
make test

# Build backend binary
make build

# Build frontend production bundle
make web-build
```

---

## 🔌 Core API Endpoints

Protected endpoints require `Authorization: Bearer <token>` when `auth.enabled: true`.

| Method | Endpoint | Access | Description |
| :--- | :--- | :---: | :--- |
| `GET` | `/healthz` | Public | Health check (PostgreSQL / Redis / MCP live status) |
| `GET` | `/api/v1/models` | Public | List available opaque AI engines (`Chase-Spark` / `Chase-Nova`) |
| `GET` | `/api/v1/assets/catalog` | Public | Live patch asset catalog (champions, augments, items, bands & icons) |
| `POST` | `/api/v1/auth/register` · `/login` | Public | User registration & JWT login |
| `GET` | `/api/v1/auth/me` | Auth | Current user profile & role |
| `POST` | `/api/v1/conversations` | Auth | Create a new conversation |
| `GET` / `PATCH` / `DELETE` | `/api/v1/conversations/:id` | Auth | List, rename, or soft-delete conversations (`user_id` isolated) |
| `POST` | `/api/v1/conversations/:id/messages` | Auth | Send chat turn (supports `stream: true` SSE, `image_ids`, `model`) |
| `POST` | `/api/v1/guides/champion` | Auth | Generate structured Champion Guide JSON / SSE |
| `POST` | `/api/v1/guides/augment-pick` | Auth | In-game Augment Multi-Pick decision (screenshot or manual multi-select) |
| `POST` / `GET` | `/api/v1/files/upload` · `/:id` | Auth | Upload & preview screenshots (≤5MB, 7-day automatic expiration) |
| `POST` / `GET` / `DELETE` | `/api/v1/knowledge/documents` | Auth / Admin | Ingest, list, or delete private notes / public knowledge docs |
| `POST` | `/api/v1/knowledge/search` | Auth | Debug Hybrid RAG (`pgvector` + `pg_trgm` RRF) retrieval |
| `POST` | `/api/v1/knowledge/sync-patch` | Admin | Sync latest online patch & expire outdated dynamic champion docs |

---

## 📚 Documentation Index

| Document | 中文 | English |
| :--- | :--- | :--- |
| **Project Overview** | [README.md](./README.md) | [README_EN.md](./README_EN.md) |
| **Product Specification (PRD)** | [docs/PRODUCT.md](./docs/PRODUCT.md) | [docs/PRODUCT_EN.md](./docs/PRODUCT_EN.md) |
| **Technical Architecture** | [docs/ARCHITECTURE.md](./docs/ARCHITECTURE.md) | [docs/ARCHITECTURE_EN.md](./docs/ARCHITECTURE_EN.md) |

---

## 👤 Author

Designed & Built by **Chase**

If you find this project helpful, feel free to give it a ⭐ Star or open an Issue / PR!
