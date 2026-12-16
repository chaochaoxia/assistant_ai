<div align="center">

# ⚡ Hextech ARAM 4.0 AI Assistant

**英雄联盟「海克斯大乱斗 4.0」全栈 AI 实战攻略助手**

*基于 Go + CloudWeGo Eino + 混合 RAG + 实时 MCP + 多模态视觉 + React 19 构建*

[![Go Version](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go)](https://go.dev/)
[![Eino](https://img.shields.io/badge/AI_Framework-CloudWeGo_Eino-6C5CE7?style=flat-square)](https://github.com/cloudwego/eino)
[![React](https://img.shields.io/badge/React-19-61DAFB?style=flat-square&logo=react)](https://react.dev/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-16_+_pgvector-336791?style=flat-square&logo=postgresql)](https://www.postgresql.org/)
[![Redis](https://img.shields.io/badge/Redis-7-DC382D?style=flat-square&logo=redis)](https://redis.io/)
[![MCP](https://img.shields.io/badge/Protocol-MCP_Streamable_HTTP-0AC8B9?style=flat-square)](https://modelcontextprotocol.io/)

**简体中文** | [English](./README_EN.md)

[📖 产品文档 (PRD)](./docs/PRODUCT.md) · [🏗️ 技术实现文档](./docs/ARCHITECTURE.md) · [📸 页面示例](#-实际页面示例) · [🚀 快速开始](#-快速开始) · [🔌 API 速查](#-核心-api-接口)

</div>

---

## ✨ 项目简介

**Hextech ARAM 4.0 AI Assistant**（作者：**Chase**）是一款面向《英雄联盟》海克斯大乱斗 4.0 版本的全栈 AI 实战助手。

针对大乱斗 4.0 **海克斯机制繁多、联动流派复杂、版本每两周更新、局内选卡时间极短** 等痛点，本项目打通了「**实时版本数据采集（MCP） → 本地混合向量知识库（Hybrid RAG） → 多模态识图决策 → 结构化图文卡片渲染**」完整闭环，同时兼容 **PC 桌面端、平板、折叠屏与 iOS/Android 手机端**，帮助玩家在选卡和出装瞬间做出高胜率或快乐整活决策。

---

## 📸 实际页面示例

### 💬 实战多轮对话（图文内联徽章 + 抽象双引擎下拉切换）
![实战对话工作台](./docs/images/chat-desktop.png)

### 📖 单英雄结构化攻略卡片（分位阶优先海克斯 + 核心联动流派 + 双流出装）
![单英雄结构化攻略](./docs/images/guide-desktop.png)

### ⚡ 局内海克斯多选一极速决策（已有海克斯多选联动 + 首选锁卡与逐项评分）
![局内海克斯多选一决策](./docs/images/augment-pick-desktop.png)

### 📱 手机端全机型响应式适配（底部原生三 Tab + 侧滑会话抽屉 + 安全区适配）
<p align="center">
  <img src="./docs/images/mobile-preview.png" alt="手机端响应式界面" width="340" />
</p>

---

## 🎯 核心特性

| 模块 | 核心能力 |
| :--- | :--- |
| **💬 实战多轮对话** | 支持 SSE 流式输出、多轮上下文记忆、Markdown 内联**英雄头像 / 装备图标 / 海克斯徽章**自动渲染；支持粘贴/拍照上传局内截图实时解析；内置 `Chase-Spark`（极速响应）与 `Chase-Nova`（旗舰综合）双引擎下拉切换，对外完全脱敏。 |
| **📖 单英雄结构化攻略** | 输入英雄名（支持别名/外号模糊检索）与 4.0 乐队机制，一键输出结构化图文卡片：分位阶（棱彩/黄金/白银）优先海克斯、核心联动流派、**高胜率稳健出装 + 整活快乐流**；支持流式容错修复与静默重试。 |
| **⚡ 局内海克斯多选一** | 支持**纯截图一键识图**或手动多选候选海克斯 + 多选「已有海克斯」下拉框，结合实时版本组合库快速输出首选锁卡、Reroll 建议、逐项评分与后续补装联动。 |
| **🧠 混合 RAG + 动态 MCP** | 独立 Go MCP Server 实时拉取线上最新 Patch、胜率梯队、英雄构筑与海克斯组合；结合 `pgvector` 语义检索 + `pg_trgm` 关键词检索（RRF 混合重排），首次查询自动沉淀至本地向量库，版本更新时自动淘汰旧 Patch 数据。 |
| **🛡️ 双前置拦截管道** | **L1/L2 内容与领域护栏**（违禁词毫秒拦截 + 英雄/海克斯白名单 + 轻量 LLM 相关性兜底）+ **查询优化器**（外号/错别字归一化、槽位抽取与参数增强）。 |
| **📱 全机型响应式体验** | 适配 iPhone 刘海屏/灵动岛安全区（`100dvh` + `viewport-fit=cover`）、移动端原生底部 Tab、手机历史会话抽屉、触屏点击式防裁切 Tooltip、前端 Canvas 无感图片压缩（≤5MB）及本地原图 7 天自动清理。 |
| **🔐 多用户与工程治理** | JWT 鉴权（支持配置一键开关）+ RBAC 角色隔离（普通用户私有笔记 vs 管理员公共库/版本同步）+ Redis Lua 限流与每日配额 + Zap 结构化日志与 `/healthz` 依赖探针。 |

---

## 🏗️ 系统架构一览

```mermaid
flowchart TB
    subgraph Client["多端前端（React 19 + TypeScript + Tailwind CSS v4）"]
        UI_Chat["实战对话（SSE / 引擎下拉 / 截图上传）"]
        UI_Guide["单英雄结构化攻略卡片"]
        UI_Pick["海克斯多选一极速决策"]
        UI_Mob["移动端适配（底部 Tab / 会话抽屉 / 触屏 Tooltip）"]
    end

    subgraph Gateway["API 网关层（Gin + Zap + JWT + Redis 限流）"]
        MW["RequestID → 日志/恢复 → CORS → JWT/RBAC → Redis 限流与日配额"]
    end

    subgraph Pipeline["AI 前置处理与编排层（CloudWeGo Eino）"]
        Guard["前置拦截器 1：违禁词 + LOL 相关性护栏"]
        Opt["前置拦截器 2：词典归一化 + 语义优化"]
        Router["抽象双引擎路由（Chase-Spark / Chase-Nova）"]
        Agent["Eino MCP ToolRunner（按需工具调用 + 懒重连）"]
        JSONFix["结构化 JSON 容错解析 + 语义校验 + 静默重试"]
    end

    subgraph Knowledge["数据与实时知识底座"]
        PG[("PostgreSQL 16\npgvector + pg_trgm 混合检索")]
        Redis[("Redis 7\n限流 / 配额 / MCP TTL 缓存")]
        MCP["独立 Go MCP Server\n(:8081/mcp · 实时版本与组合库)"]
        FS["本地原图存储\n(7天自动定时清理)"]
    end

    Client -->|HTTP / SSE| Gateway
    Gateway --> Guard --> Opt --> Router
    Router <--> Agent
    Router --> JSONFix
    Router <--> PG
    Agent <--> MCP
    MCP <--> Redis
    MCP -.->|"Cache-Aside 动态反哺 & Patch 版本淘汰"| PG
    Gateway <--> Redis
    Gateway <--> FS
```

> 更深入的模块拆解、时序图、数据库表结构与关键权衡，请查阅 [**技术实现文档 (docs/ARCHITECTURE.md)**](./docs/ARCHITECTURE.md)。

---

## 🛠️ 技术栈

| 层级 | 技术选型 | 说明 |
| :--- | :--- | :--- |
| **后端语言与框架** | Go 1.26 · Gin 1.12 · GORM 1.31 | 高性能并发接口、SSE 流式推送与 ORM |
| **AI 编排与协议** | CloudWeGo Eino 0.9 · `mcp-go` 1.9 | ChatModel 抽象、ToolRunner、MCP Client/Server |
| **数据库与检索** | PostgreSQL 16 · `pgvector` · `pg_trgm` | 关系型多用户存储 + 2048 维向量语义 & 关键词 RRF 混合检索 |
| **缓存与限流** | Redis 7 (`go-redis` v9) | Lua 原子限流、每日配额、MCP 版本分区 TTL 缓存 |
| **配置与可观测** | Viper · `godotenv` · Zap · Lumberjack | YAML + `.env` 分层配置、结构化日志与轮转 |
| **前端技术栈** | React 19 · TypeScript 5.8 · Vite 6 · Tailwind CSS v4 | 海克斯暗黑鎏金主题、富文本图标渲染、全机型响应式 |

---

## 📂 目录结构

```text
assistant_ai/
├── cmd/
│   ├── server/                 # 主后端服务入口（HTTP / SSE / 后台巡检任务）
│   ├── mcp-arammayhem/         # 独立 Go MCP Server（实时版本数据与组合检索）
│   └── ingest/                 # 静态 Markdown 知识库向量化入库 CLI
├── configs/
│   ├── config.yaml             # 应用默认配置（无任何明文密钥）
│   ├── lol_dictionary.yaml     # 英雄/海克斯/装备/乐队别名与纠错词典
│   └── blocked_words.txt       # 前置违禁词词库
├── docs/                       # 中英双语产品文档与技术实现文档
│   ├── PRODUCT.md / PRODUCT_EN.md
│   └── ARCHITECTURE.md / ARCHITECTURE_EN.md
├── internal/
│   ├── ai/
│   │   ├── agent/              # Eino ToolRunner（MCP 懒绑定与多步工具调用）
│   │   ├── callback/           # Zap 回调追踪（Token 统计与耗时记录）
│   │   ├── guard/              # 前置拦截器 1：安全与领域相关性护栏
│   │   ├── llm/                # OpenAI 兼容多厂商模型工厂与参数映射
│   │   ├── memory/             # 多轮对话窗口裁剪与历史文本摘要构建
│   │   ├── prompt/             # YAML 提示词注册表、多模态组装与 JSON 容错解析
│   │   ├── rag/                # Markdown 分层切分、Embedding、混合检索与动态同步
│   │   ├── rewriter/           # 前置拦截器 2：词典归一化与查询优化器
│   │   └── tool/               # Eino MCP Client 封装（支持断线自动重连）
│   ├── config/                 # 配置加载、双引擎路由解析与脱敏目录生成
│   ├── handler/                # Gin HTTP / SSE 处理器
│   ├── mcpserver/arammayhem/   # MCP 工具实现、HTML/JSON 解析与 Riot 富文本清洗
│   ├── model/                  # GORM 数据模型
│   ├── pkg/                    # auth(JWT) / cache(Redis) / database / logger / ratelimit / storage
│   ├── repo/                   # 数据访问层（严格按 user_id 隔离）
│   ├── router/                 # 路由装配与中间件链
│   └── service/                # 核心业务服务（Chat / Guide / Knowledge / File / Asset / Auth）
├── knowledge/                  # 静态基础规则与海克斯机制知识库文档
├── migrations/                 # 000001 ~ 000006 PostgreSQL 增量迁移脚本
├── prompts/                    # 模块化 YAML 提示词模板（chat / system / rag / agent）
├── web/                        # React 19 + Vite + Tailwind CSS v4 多端前端
├── docker-compose.yaml         # PostgreSQL (pgvector) + Redis 7 本地编排
├── Makefile                    # 常用启动、构建、入库与测试命令
└── .env.example                # 环境变量模板
```

---

## 🚀 快速开始

### 1. 环境准备

- **Go** `1.26+`
- **Node.js** `20+` & `npm`
- **PostgreSQL 16**（需安装 `pgvector` 与 `pg_trgm` 扩展）
- **Redis 7**（推荐使用 Docker Desktop 一键拉起）

### 2. 配置环境变量

复制模板并填写真实密钥（`.env` 已被 `.gitignore` 忽略，切勿提交到仓库）：

```bash
cp .env.example .env
```

关键变量说明：

| 环境变量 | 必填 | 说明 |
| :--- | :---: | :--- |
| `AUTH_JWT_SECRET` | 是 | JWT 签名密钥（建议 32 位以上随机字符串） |
| `DB_HOST` / `DB_PORT` / `DB_USER` / `DB_PASSWORD` / `DB_NAME` | 是 | PostgreSQL 连接参数（默认库名 `lol`） |
| `AI_DEEPSEEK_API_KEY` | 是 | 后端极速引擎（对外映射为 `Chase-Spark`）密钥 |
| `AI_QWEN_API_KEY` | 可选 | 后端旗舰引擎（对外映射为 `Chase-Nova`）密钥 |
| `AI_EMBEDDING_API_KEY` | 是 | 向量化 Embedding 模型密钥（用于 RAG 知识库） |
| `AUTH_ENABLED` | 否 | 是否开启 JWT 鉴权（默认 `true`，本地调试可设为 `false`） |

### 3. 启动基础依赖与数据库迁移

```bash
# 使用 Docker 启动 PostgreSQL (pgvector) 与 Redis 7
make db-up
make redis-up

# 依次执行 migrations/000001 ~ 000006 SQL 迁移脚本
for f in migrations/*.sql; do
  psql -h localhost -U postgres -d lol -f "$f"
done

# 导入静态海克斯大乱斗 4.0 基础规则知识库
make ingest
```

### 4. 启动后端服务、MCP 与前端

打开三个终端窗口分别运行：

```bash
# 终端 1：启动独立 Go MCP Server（默认监听 127.0.0.1:8081/mcp）
make mcp-run

# 终端 2：启动主 Go 后端服务（默认监听 0.0.0.0:8080）
make run

# 终端 3：启动前端开发服务（监听 0.0.0.0:5173，支持同一局域网下手机直接访问）
cd web && npm install && npm run dev
```

访问地址：
- **本机浏览器**：`http://localhost:5173`
- **同一局域网手机/平板**：`http://<你的电脑局域网IP>:5173`（Vite 已配置 `/api` 与 `/healthz` 反向代理，手机无需额外配置后端地址）

### 5. 运行测试与生产构建

```bash
# 运行全部 Go 单元测试
make test

# 编译主后端二进制
make build

# 编译前端生产静态资源
make web-build
```

---

## 🔌 核心 API 接口

所有受保护接口默认通过 `Authorization: Bearer <token>` 鉴权（可通过 `auth.enabled: false` 关闭用于本地调试）。

| 方法 | 路径 | 权限 | 说明 |
| :--- | :--- | :---: | :--- |
| `GET` | `/healthz` | 公开 | 健康检查（PostgreSQL / Redis / MCP 实时状态） |
| `GET` | `/api/v1/models` | 公开 | 获取当前可用抽象引擎列表（`Chase-Spark` / `Chase-Nova`） |
| `GET` | `/api/v1/assets/catalog` | 公开 | 获取最新 Patch 英雄/海克斯/装备/乐队图标字典 |
| `POST` | `/api/v1/auth/register` · `/login` | 公开 | 用户注册与登录（签发 JWT） |
| `GET` | `/api/v1/auth/me` | 登录 | 获取当前登录用户信息与角色 |
| `POST` | `/api/v1/conversations` | 登录 | 新建多轮对话会话 |
| `GET` / `PATCH` / `DELETE` | `/api/v1/conversations/:id` | 登录 | 查询、重命名、删除会话（按 `user_id` 强隔离） |
| `POST` | `/api/v1/conversations/:id/messages` | 登录 | 发送多轮消息（支持 `stream: true` SSE、携图 `image_ids`、指定 `model`） |
| `POST` | `/api/v1/guides/champion` | 登录 | 生成单英雄结构化攻略 JSON / SSE |
| `POST` | `/api/v1/guides/augment-pick` | 登录 | 局内海克斯多选一极速决策（支持纯截图或候选多选 + 已有海克斯） |
| `POST` / `GET` | `/api/v1/files/upload` · `/:id` | 登录 | 局内截图上传与鉴权预览（单图 ≤ 5MB，7 天自动过期清理） |
| `POST` / `GET` / `DELETE` | `/api/v1/knowledge/documents` | 登录 / Admin | 私有笔记或公共静态知识库入库、查询与删除 |
| `POST` | `/api/v1/knowledge/search` | 登录 | 混合 RAG 语义 + 关键词 RRF 检索调试 |
| `POST` | `/api/v1/knowledge/sync-patch` | Admin | 手动触发线上最新 Patch 版本同步并淘汰旧动态知识 |

---

## 📚 延伸文档

| 文档 | 中文版 | English |
| :--- | :--- | :--- |
| **项目主页介绍** | [README.md](./README.md) | [README_EN.md](./README_EN.md) |
| **产品需求文档 (PRD)** | [docs/PRODUCT.md](./docs/PRODUCT.md) | [docs/PRODUCT_EN.md](./docs/PRODUCT_EN.md) |
| **技术实现与架构文档** | [docs/ARCHITECTURE.md](./docs/ARCHITECTURE.md) | [docs/ARCHITECTURE_EN.md](./docs/ARCHITECTURE_EN.md) |

---

## 👤 作者

Designed & Built by **Chase**

如果这个项目对你有帮助，欢迎点亮 ⭐ Star 或提交 Issue / PR 一起交流！
