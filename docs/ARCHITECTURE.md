<div align="center">

# 🏗️ 技术实现与架构设计文档

**Hextech ARAM 4.0 AI Assistant — 全栈架构、AI 编排、混合 RAG 与 MCP 实现细节**

**简体中文** | [English](./ARCHITECTURE_EN.md)

[🏠 返回首页](../README.md) · [📖 产品文档 (PRD)](./PRODUCT.md)

</div>

---

## 1. 总体分层架构

后端采用清晰的 Clean/Layered Go 工程分层，前端采用 Vite + React 19 单页应用，独立部署的 Go MCP Server 通过 Streamable HTTP 协议与主服务解耦通信：

```mermaid
flowchart LR
    subgraph Web["前端层 (React 19 + TS + Tailwind v4)"]
        Views["Chat / Guide / AugmentPick / Modals"]
        Catalog["CatalogIndex 内存实体分词与图标渲染"]
        Compress["Canvas 前端图片无感压缩"]
    end

    subgraph HTTP["接入与治理层 (Gin)"]
        MW["RequestID / ZapLogger / Recovery / CORS"]
        AuthMW["JWTAuth + RBAC (user/admin)"]
        LimitMW["Redis Lua 滑动限流 & 日配额"]
        Handlers["Chat / Guide / Knowledge / File / Asset / Auth"]
    end

    subgraph Service["业务与 AI 编排层 (Eino)"]
        Guard["InputGuard (L1 规则 + L2 轻模型)"]
        Opt["QueryOptimizer (词典归一化 + 语义改写)"]
        Pool["双引擎池 (Chase-Spark / Chase-Nova)"]
        ToolRun["Eino Lazy ToolRunner"]
        Sync["DynamicSyncer (Cache-Aside + PatchWatcher)"]
        Ret["HybridRetriever (pgvector + pg_trgm RRF)"]
    end

    subgraph Infra["基础设施与外部数据源"]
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

## 2. AI 编排与抽象双引擎路由

### 2.1 多厂商统一工厂（`internal/ai/llm`）

项目基于 **CloudWeGo Eino** 的 `eino-ext/components/model/openai` 统一接入 OpenAI 兼容协议模型，并在 `internal/ai/llm/chat_model.go` 中完成跨厂商参数差异封装：

- **思考模式统一关闭**：避免慢思考耗尽 Token 或污染结构化 JSON / 流式正文：
  - DeepSeek 通道自动透传 `ExtraFields: {"thinking": {"type": "disabled"}}`，并将 `max_tokens` 钳位在 `<= 8192`；
  - Qwen 通道自动透传 `ExtraFields: {"enable_thinking": false}`。
- **JSON 强约束模式**：单英雄攻略、海克斯多选一与前置快模型通过 `llm.WithJSONObjectFormat()` 开启 `response_format: {"type": "json_object"}` 并设置低温（`temperature <= 0.35`）。
- **密钥隔离保护**：`internal/config/config.go` 中通过 `belongsToOtherProvider` 防护不同厂商 API Key 串用。

### 2.2 全链路抽象引擎脱敏（`Chase-Spark` / `Chase-Nova`）

系统对外完全隔离底层供应商与模型名，由 `internal/config/config.go` 与 `internal/service/chat_service.go` 协同完成双向映射：

- `GET /api/v1/models` 仅返回 `id`（`chase-spark` / `chase-nova`）、`label`（`Chase-Spark` / `Chase-Nova`）、`supports_vision` 与 `description`；
- 请求携带 `model: "chase-spark"` 或 `"chase-nova"` 进入 `ChatService.selectChatTarget`：
  1. 文本对话：按用户所选引擎路由至对应 `ChatModel` 及独立绑定的 MCP `ToolRunner`；
  2. 携图对话：优先尊重用户所选且支持视觉的引擎（两者均原生支持多模态）；若未指定或选中纯文本模型，则默认回落至 `vision_llm`（`Chase-Spark`）；
  3. 攻略与多选一（含截图）：默认走 `guide_llm` / `vision_llm`（`Chase-Spark`）；
- 返回值、SSE `done` 事件、落库 `messages.model` 以及 `GET /conversations/:id/messages` 均统一转换为抽象 ID，历史旧数据亦自动脱敏。

### 2.3 模块化 YAML 提示词注册表（`prompts/` + `internal/ai/prompt`）

所有系统提示词、任务模板均独立维护在 `prompts/` 目录下的 YAML 文件中（如 `aram_chat`、`champion_guide`、`augment_pick`、`input_guard`、`query_optimizer`），启动时加载到 `prompt.Registry`，结合 Eino `schema.MessagesPlaceholder` 动态注入 `chat_history` 与 `reference_data`。

---

## 3. 双前置拦截器流水线

所有 AI 推理入口（对话、英雄攻略、海克斯多选一）均经过两级前置拦截器：

1. **前置拦截器 1 — `InputGuard`（安全与 LOL 领域相关性护栏）**：
   - **L1 规则层（微秒级）**：基于 `configs/blocked_words.txt` 检测违禁词与常见 Prompt 注入特征；命中英雄全量白名单（启动时从图标字典动态合并 173 位英雄）或海克斯/装备词典则直接放行，零 LLM 开销；
   - **L2 轻模型兜底层**：仅对未命中白名单的模糊文本调用 `fast_llm`（低温 `0.1` + 关闭思考 + JSON 模式）判定是否与 LOL/海克斯大乱斗相关，无关闲聊直接以 `40002` 拦截；携图请求允许短文案/空文案但仍严格执行违禁词校验。
2. **前置拦截器 2 — `QueryOptimizer`（词典归一化 + 语义优化）**：
   - 先基于 `configs/lol_dictionary.yaml` 将社区外号（如“螃蟹” → “厄加特”、“铁男” → “莫德凯撒”、“秘术重拳” → “秘术冲拳”）归一化为标准词；
   - 再通过 `fast_llm` 轻量纠错并抽取英雄、乐队、候选海克斯槽位；若超时自动降级到纯词典归一化，保证主流程可用性。

---

## 4. 混合 RAG 与动态版本 MCP 闭环

```mermaid
sequenceDiagram
    participant User as 用户 / 前端
    participant Svc as GuideService / ChatService
    participant Sync as DynamicSyncer
    participant PG as PostgreSQL (pgvector + pg_trgm)
    participant MCP as Go MCP Server (:8081)
    participant Redis as Redis 7

    User->>Svc: 查询英雄攻略 / 实时问答
    Svc->>Sync: EnsureChampionKnowledge(champion)
    Sync->>MCP: get_latest_patch()
    MCP->>Redis: 查询 Patch 缓存 (TTL 30m)
    MCP-->>Sync: 返回 active_patch (如 26.24)
    Sync->>PG: 检查 (entity_key, patch_version) 是否已有 ready 文档
    alt 本地已命中当前版本
        PG-->>Sync: 命中 (0 次远端拉取)
    else 未命中或版本已更新
        Sync->>MCP: get_champion_build(champion)
        MCP->>Redis: 查询/写入按 Patch 分区缓存 (TTL 12h)
        MCP-->>Sync: 返回最新胜率、海克斯推荐与出装
        Sync->>PG: 切片 + 2048维 Embedding 入库 (status=ready)
        Sync->>PG: 将旧 Patch 文档标记为 stale
    end
    Svc->>PG: HybridSearch (pgvector 余弦相似度 + pg_trgm 关键词 RRF)
    PG-->>Svc: Top-K 精准上下文 (reference_data)
    Svc-->>User: 流式返回图文攻略 / 问答结果
```

### 4.1 静态 + 动态分层知识库设计

- **静态基础库（`doc_type = 'static'`）**：`knowledge/lol_aram_hextech_4_0.md` 仅沉淀 4.0 基础规则、海克斯机制说明与别名词典，由 `cmd/ingest` 按 Markdown `## / ###` 标题层级切片并做超长段落二次切分（单块 ≤ 800 字）。
- **动态版本英雄库（`doc_type = 'dynamic_champion'`）**：首次查询某英雄时通过 `DynamicSyncer` 以 Cache-Aside 模式拉取 MCP 数据、自动向量化并写入 `pgvector`；同时在后台定时运行 `PatchWatcher`，一旦线上 Patch 升级，自动将旧版本动态文档标记为 `stale`（检索时自动过滤），彻底解决“攻略过期”问题。
- **用户私有库（`visibility = 'private'`）**：用户在前端「知识库」弹窗导入的个人笔记仅对其本人可见，检索 SQL 严格限定 `(visibility = 'public' OR user_id = ?)`。

### 4.2 Hybrid RRF 混合检索（`internal/ai/rag/retriever.go`）

纯向量检索对游戏专有名词（如「装甲冲击」「秘术冲拳」「亮出你的剑」）偶发召回偏移，因此 `migrations/000006_rbac_and_hybrid_rag.sql` 引入 `pg_trgm` GIN 索引，检索时双路并行：

1. **语义路**：基于 2048 维 Embedding 执行 `pgvector` 余弦距离召回；
2. **关键词路**：基于 `pg_trgm` `word_similarity` 对 `heading + content` 做精确与模糊子串召回；
3. **RRF 融合重排**：采用 Reciprocal Rank Fusion 公式合并两路排名并做阈值过滤，显著提升冷门海克斯与装备词条的命中率。

### 4.3 独立 Go MCP Server 与懒重连（`cmd/mcp-arammayhem`）

- 使用 `mark3labs/mcp-go` 实现 Streamable HTTP MCP Server（默认 `127.0.0.1:8081/mcp`），暴露 5 个工具：
  - `get_latest_patch`：获取线上最新 Patch 版本号；
  - `get_champion_tier_list`：获取当前版本胜率梯队榜；
  - `get_champion_build`：获取单英雄海克斯优先级、组合与出装数据；
  - `search_augments`：按名称/关键词检索海克斯描述（内置 `CleanMarkup` 清洗 Riot `<shield>`/`<magicDamage>` XML 标签）；
  - `search_augment_combos`：按已有海克斯反查强力联动组合。
- 主服务通过 `internal/ai/tool/mcp_client.go` 封装 Eino MCP Client，内置**懒重连 + 心跳 Ping**，MCP Server 重启后主服务无需重启即可自动恢复工具调用。

---

## 5. 多模态截图与结构化 JSON 容错

### 5.1 多模态低成本记忆策略

- **前端预处理**：`web/src/lib/imageUpload.ts` 利用 HTML5 Canvas 对超过阈值的大图自动等比缩放与压缩（单张 ≤ 5MB），降低移动端流量与上传延迟。
- **后端存储与 7 天自动清理**：原图存储于 `uploads/`（通过 `Storage` 接口预留 OSS 扩展点），`attachments` 表记录归属 `user_id` 与 MIME 类型；后台清理协程每 6 小时巡检一次，自动删除超过 7 天的原图与元数据记录。
- **多轮上下文省流策略**：只有**当前轮**上传的图片才会读取 Base64 塞入 Eino `UserInputMultiContent`；历史轮次由 `memory.BuildHistory` 仅加载助手的文字分析结论（并附轻量 `[用户此前上传了N张游戏截图]` 提示），既保持追问连贯性又大幅节省视觉 Token。

### 5.2 结构化 JSON 容错解析与静默重试

为杜绝攻略与多选一接口因模型输出多余前后缀、嵌套包裹、或将对象误输出为数组而导致的解析失败或空白卡片：

1. **字段级反序列化兼容**（`internal/ai/prompt/types.go`）：自定义 `PriorityAugmentTiers.UnmarshalJSON` 与 `ChampionBuilds.UnmarshalJSON`，兼容对象与数组两种常见输出形态；
2. **多阶段 JSON 提取与修复**：剥离 Markdown 代码块 → 提取首个完整顶层 JSON → 单键壳层解包 → 尾逗号修复；
3. **业务语义校验（`Validatable`）**：`ChampionGuideOutput.Validate()` 拒绝空的 `champion_name` 或空内容壳子，`AugmentPickOutput.Validate()` 拒绝空的 `best_pick`；
4. **流式静默重试**：`GuideService` / `GuideHandler` 在流式解析或语义校验失败时（非 `length` 截断导致）自动发起 1 次静默重试，前端全程无感知，大幅提升成功率。

---

## 6. 数据库设计

基于 PostgreSQL 16 + `pgvector` + `pg_trgm`，通过 `migrations/000001` ~ `000006` 演进维护 6 张核心表：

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

## 7. 前端图文渲染与全机型适配

- **图标字典与内联实体解析**（`web/src/lib/catalog.ts` + `web/src/components/RichMarkdown.tsx`）：启动时拉取 `GET /api/v1/assets/catalog`（173 位英雄、298 个海克斯、200 件装备与 8 个乐队机制及图标 URL），通过 Trie/正则在 Markdown AST 文本节点中自动切分实体并渲染带图标的 `InlineEntityPill`。
- **防裁切 Portal Tooltip**（`web/src/components/HoverTooltip.tsx`）：通过 `ReactDOM.createPortal` 挂载至 `document.body` + `position: fixed` 动态视口钳位，彻底避免被 `overflow-y-auto` 容器裁切；同时兼容桌面端悬停与移动端点击展开。
- **全机型响应式布局**：
  - `100dvh` + `viewport-fit=cover` + `.safe-top/.safe-bottom` 适配刘海屏与底部手势栏；
  - `< 768px` 切换底部原生 Tab 栏，`< 1024px` 实战对话自动启用顶部「会话抽屉」侧滑栏；
  - 移动端表单输入统一 `16px` 防 iOS 缩放，Markdown 表格自动包裹横向滚动容器；
  - 三个主工作台采用 CSS `hidden` 显隐保活 + `sessionStorage` 缓存，切 Tab 不丢失正在生成的流或已渲染攻略卡片。

---

## 8. 工程化与安全治理

- **鉴权与开关**：JWT（HS256）+ RBAC 角色控制（`POST /knowledge/sync-patch` 与公共静态库写入仅限 `admin`），支持通过 `auth.enabled: false` 快速切入本地免登调试模式。
- **Redis Lua 限流与日配额**：`internal/pkg/cache/redis.go` 通过 Lua 原子脚本实现每分钟通用限流（60 RPM）、AI 接口限流（20 RPM）、每日 AI 推理配额（200 次）与每日图片上传配额（50 次）；Redis 异常时优雅降级放行不阻塞主业务。
- **结构化可观测性**：全链路注入 `X-Request-ID` 与 `user_id`，通过 Zap 记录每次请求的耗时、Token 消耗与最终回复摘要（不刷屏打印思考流或逐字 Delta），`/healthz` 实时暴露 PostgreSQL / Redis / MCP 连接状态。
