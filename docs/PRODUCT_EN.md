<div align="center">

# 📖 Product Requirements Document (PRD)

**Hextech ARAM 4.0 AI Assistant — Full-Stack Strategy & Decision Copilot**

[简体中文](./PRODUCT.md) | **English**

[🏠 Back to README](../README_EN.md) · [🏗️ Technical Architecture](./ARCHITECTURE_EN.md)

</div>

---

## 1. Background & User Pain Points

*League of Legends: Hextech ARAM 4.0* introduces hundreds of Prismatic / Gold / Silver augments alongside 4.0 Band mechanics. Players consistently struggle with four friction points:

1. **Tight In-Game Decision Windows**: Augment selection timers last only ~15 seconds—too short to browse static tier-list sites manually.
2. **High Combinatorial Complexity**: An augment's real value depends heavily on the interplay between *champion kit + already owned augments + item build*, which static lists cannot evaluate dynamically.
3. **Rapid Bi-Weekly Patch Churn**: Balance patches ship roughly every two weeks; vanilla LLMs suffer from stale knowledge and hallucinate removed augments.
4. **Information Density & Multi-Device Habits**: Walls of plain text are slow to scan mid-match, and many PC players use their **smartphones** beside the keyboard to snap screens or look up builds.

**Product Vision**: Build a vertical gaming AI copilot that delivers **sub-5-second responses, icon-rich visual clarity, live patch accuracy, and native-grade mobile/desktop ergonomics**, covering both **High-Winrate Climbing** and **Fun Off-Meta Synergies**.

---

## 2. Target Personas & Use Cases

| Persona | Scenario | Core Need |
| :--- | :--- | :--- |
| **Casual / Ranked ARAM Players (PC / Dual Monitor)** | Looking up priority augments & builds during champion select / loading screen | Structured visual guide cards in seconds: priority augments, key combos, high-winrate & fun builds |
| **Mobile Companion Players (In-Game Camera / Screenshot)** | Playing on PC while holding a phone on the same LAN to capture the augment selection screen | Thumb-friendly mobile UI, direct camera/photo upload, zero-typing instant pick recommendations |
| **Hardcore ARAM & Theorycraft Players** | Asking follow-up questions on niche synergies and saving custom build notes | Multi-turn contextual chat + private user-isolated Markdown knowledge notes auto-recalled during chat |

---

## 3. Core Product Modules

### 3.1 Live Multi-Turn Chat

- **Real-Time SSE Streaming**: Token-by-token streaming with instant abort control.
- **Inline Entity Icon Rendering**: Champion, augment, and item names in Markdown replies automatically render as interactive icon pills; desktop hover and mobile tap open viewport-clamped Portal tooltips with full descriptions.
- **Multimodal Screenshot Analysis**: Paste (`Ctrl+V`), drag-and-drop, or upload from mobile gallery/camera (automatic client-side Canvas compression ≤5MB, up to 3 images per turn). Follow-up turns reuse text memory without re-sending old image payloads.
- **Opaque Dual-Engine Dropdown**:
  - `Chase-Spark` (default): Ultra-fast responses for quick Q&A, structured guides, and screenshot recognition;
  - `Chase-Nova`: Flagship comprehensive reasoning for complex match analysis and screenshot recognition;
  - Underlying vendor/model identifiers are completely abstracted away from the client. Supports click/tap dropdown and desktop scroll-wheel switching with `localStorage` persistence.
- **Conversation Management**: Create, auto-title, rename, and soft-delete conversations; persistent sidebar on desktop, slide-over history drawer on mobile/tablet.

![Live Chat Workbench](./images/chat-desktop.png)

### 3.2 Structured Champion Guide Workbench

- **Streamlined Input**: Pick a champion (fuzzy search across 173 champions by Chinese/English names & community aliases, plus one-click hot picks) and optionally select a 4.0 Band mechanic.
- **Visual Strategy Card**:
  1. **Champion Header**: Portrait, tier badge, live patch win rate, and one-line strategic summary;
  2. **Tiered Priority Augments**: Three-column breakdown (Prismatic / Gold / Silver) with S/A priority tags, icons, and rationale;
  3. **Core Synergy Combos**: Formula cards (Augment A + Augment B), synergy explanation, and paired items;
  4. **Dual Build Paths**: High-Winrate Build (starters, boots, core sequence, situational pivots) side-by-side with a Fun Off-Meta Build (prerequisite augments, core items, gameplay loop, and risk callouts).
- **Tab State Keep-Alive**: Switching between tabs preserves active guide cards, uploads, and ongoing streams without losing state.

![Champion Guide Card](./images/guide-desktop.png)

### 3.3 In-Game Augment Multi-Pick Workbench

- **Dual Input Modes**:
  - **One-Shot Screenshot Mode**: Upload or paste the in-game selection screen—no manual typing required;
  - **Manual Multi-Select Mode**: Choose champion + tier + 2–6 candidate augments, plus a searchable multi-select **Owned Augments** dropdown to compute live synergies.
- **Decision Card**:
  - Highlighted **Best Pick** banner and explicit **Lock vs. Reroll** recommendation;
  - Per-option 0–10 score bars, verdicts, and ranking order;
  - Follow-up item recommendations and fun-build pivot cues.

![Augment Multi-Pick Decision](./images/augment-pick-desktop.png)

### 3.4 Knowledge Base & Patch Lifecycle

- **Three-Tier Knowledge Assets**:
  1. **Public Static Base KB**: Hextech ARAM 4.0 rules, augment mechanics, and alias glossary (admin-managed);
  2. **Dynamic Patch Champion KB**: Lazily populated from live MCP data on first champion query and auto-invalidated when a new patch rolls out;
  3. **Private User Notes**: Per-user Markdown notes strictly isolated by `user_id`.

---

## 4. Cross-Device Responsive UX Standards

Designed for **iPhones (SE through notched / Dynamic Island), Android phones, foldables, tablets, and desktops**:

- **Dynamic Viewport & Safe Areas**: Uses `100dvh` + `viewport-fit=cover` + safe-area insets so mobile browser bars and home indicators never clip the chat composer.
- **Mobile Bottom Navigation**: Below `768px`, the top navigation condenses to a single row and primary tabs move to a thumb-reachable bottom bar.
- **Touch Ergonomics**: Enforces `16px` mobile inputs to prevent iOS Safari focus zoom, enables `touch-action: manipulation`, provides tap-to-toggle tooltips, and wraps Markdown tables in horizontal scroll containers.

<p align="center">
  <img src="./images/mobile-preview.png" alt="Mobile Responsive UI" width="320" />
</p>

---

## 5. Security, Isolation & Governance

- **Multi-Tenant Isolation**: Conversations, messages, uploaded screenshots, and private KB documents are strictly scoped to `user_id`; JWT auth can be toggled via config for production vs. local debugging.
- **Safety & Domain Guardrails**: Pre-processing blocks prohibited content, prompt injection attempts, and off-topic queries before expensive inference.
- **Storage Hygiene & Quotas**: Client-side image compression + 7-day automatic local image cleanup + Redis per-minute rate limiting and daily AI/upload quotas.

---

## 6. Roadmap

- [x] Streaming multi-turn chat + dual safety & query-optimization interceptors
- [x] Structured Champion Guide + Multimodal Augment Multi-Pick workbench
- [x] `pgvector + pg_trgm` Hybrid RAG + standalone Go MCP live patch integration
- [x] Opaque `Chase-Spark / Chase-Nova` dual-engine routing + full mobile responsive UI
- [ ] Cloud Object Storage (OSS / S3) & CDN image acceleration
- [ ] Full 5v5 Team Comp & Counter-Build Analyzer
- [ ] Desktop overlay with global hotkey screenshot capture
