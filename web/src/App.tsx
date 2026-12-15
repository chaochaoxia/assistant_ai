import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  BookOpen,
  Database,
  LogIn,
  LogOut,
  MessageSquare,
  Shield,
  Sparkles,
  Zap,
} from 'lucide-react'
import { AuthModal } from './components/AuthModal'
import { AugmentPickView } from './components/AugmentPickView'
import { ChampionGuideView } from './components/ChampionGuideView'
import { ChatView } from './components/ChatView'
import { KnowledgeModal } from './components/KnowledgeModal'
import { api, getToken, setToken } from './lib/api'
import { CatalogIndex, EMPTY_CATALOG } from './lib/catalog'
import type { AssetCatalog, HealthStatus, User } from './types/api'

type TabKey = 'chat' | 'guide' | 'augment'

function StatusDot({ label, status }: { label: string; status?: string }) {
  const ok = status === 'ok'
  return (
    <span
      title={`${label}: ${status || 'unknown'}`}
      className="inline-flex items-center gap-1 rounded-md border border-white/10 bg-[#0a1425] px-2 py-0.5 text-[11px] text-slate-300"
    >
      <span
        className={`h-1.5 w-1.5 rounded-full ${
          ok ? 'bg-emerald-400 shadow-[0_0_6px_#34d399]' : 'bg-amber-400'
        }`}
      />
      {label}
    </span>
  )
}

export default function App() {
  const [tab, setTab] = useState<TabKey>('chat')
  const [activeConvId, setActiveConvId] = useState('')
  const [rawCatalog, setRawCatalog] = useState<AssetCatalog>(EMPTY_CATALOG)
  const [health, setHealth] = useState<HealthStatus | null>(null)
  const [user, setUser] = useState<User | null>(null)
  const [authModalOpen, setAuthModalOpen] = useState(false)
  const [knowledgeOpen, setKnowledgeOpen] = useState(false)

  const catalog = useMemo(() => new CatalogIndex(rawCatalog), [rawCatalog])

  const loadCatalog = useCallback(async () => {
    try {
      const cat = await api.getCatalog()
      setRawCatalog(cat)
    } catch {
      // 后端或索引暂不可用时保留默认空字典，不阻断页面
    }
  }, [])

  const bootstrap = useCallback(async () => {
    void loadCatalog()
    try {
      const h = await api.getHealth()
      setHealth(h)
      if (!h.auth_enabled) {
        api
          .getMe()
          .then(setUser)
          .catch(() => {})
        return
      }
      if (getToken()) {
        try {
          const me = await api.getMe()
          setUser(me)
        } catch {
          setToken('')
          setAuthModalOpen(true)
        }
      } else {
        setAuthModalOpen(true)
      }
    } catch {
      // 后端未启动时允许页面打开
    }
  }, [loadCatalog])

  useEffect(() => {
    void bootstrap()
  }, [bootstrap])

  const handleLogout = () => {
    setToken('')
    setUser(null)
    if (health?.auth_enabled) {
      setAuthModalOpen(true)
    }
  }

  return (
    <div className="flex h-screen flex-col overflow-hidden">
      {/* 顶部海克斯科技导航栏 */}
      <header className="shrink-0 border-b border-[#c8aa6e]/25 bg-[#070f1d]/95 px-4 py-2.5 backdrop-blur">
        <div className="mx-auto flex max-w-[1440px] flex-wrap items-center justify-between gap-3">
          {/* 左侧品牌 */}
          <div className="flex items-center gap-3">
            <div className="flex h-9 w-9 items-center justify-center rounded-xl border border-[#c8aa6e]/50 bg-gradient-to-br from-[#0ac8b9]/25 to-[#c8aa6e]/20 shadow-inner">
              <Sparkles className="h-5 w-5 text-[#0ac8b9]" />
            </div>
            <div>
              <div className="flex items-center gap-2">
                <h1 className="text-sm font-bold tracking-wide text-[#f0e6d2] sm:text-base">
                  海克斯大乱斗 4.0 AI 攻略助手
                </h1>
                {rawCatalog.patch && (
                  <span className="rounded border border-[#c8aa6e]/45 bg-[#c8aa6e]/12 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-[#e6c989]">
                    Patch {rawCatalog.patch}
                  </span>
                )}
              </div>
              <div className="hidden text-[11px] text-slate-400 sm:block">
                Eino + 混合 RAG + arammayhem MCP 实时图文攻略
              </div>
            </div>
          </div>

          {/* 中央三大主功能切换 */}
          <nav className="flex items-center gap-1 rounded-xl border border-[#c8aa6e]/25 bg-[#0a1426] p-1">
            <button
              type="button"
              onClick={() => setTab('chat')}
              className={`inline-flex items-center gap-1.5 rounded-lg px-3.5 py-1.5 text-xs font-semibold transition ${
                tab === 'chat'
                  ? 'bg-gradient-to-r from-[#0ac8b9]/25 to-[#0891b2]/25 text-[#5eead4] ring-1 ring-[#0ac8b9]/50'
                  : 'text-slate-300 hover:bg-white/5 hover:text-white'
              }`}
            >
              <MessageSquare className="h-3.5 w-3.5" />
              实战对话
            </button>
            <button
              type="button"
              onClick={() => setTab('guide')}
              className={`inline-flex items-center gap-1.5 rounded-lg px-3.5 py-1.5 text-xs font-semibold transition ${
                tab === 'guide'
                  ? 'bg-gradient-to-r from-[#c8aa6e]/25 to-[#a8823c]/25 text-[#f0d89d] ring-1 ring-[#c8aa6e]/55'
                  : 'text-slate-300 hover:bg-white/5 hover:text-white'
              }`}
            >
              <BookOpen className="h-3.5 w-3.5" />
              英雄攻略
            </button>
            <button
              type="button"
              onClick={() => setTab('augment')}
              className={`inline-flex items-center gap-1.5 rounded-lg px-3.5 py-1.5 text-xs font-semibold transition ${
                tab === 'augment'
                  ? 'bg-gradient-to-r from-amber-500/20 to-cyan-500/20 text-amber-200 ring-1 ring-amber-400/50'
                  : 'text-slate-300 hover:bg-white/5 hover:text-white'
              }`}
            >
              <Zap className="h-3.5 w-3.5" />
              海克斯三选一
            </button>
          </nav>

          {/* 右侧状态 + 知识库 + 账号 */}
          <div className="flex items-center gap-2">
            {health && (
              <div className="hidden items-center gap-1.5 xl:flex">
                <StatusDot label="PG" status={health.database} />
                <StatusDot label="Redis" status={health.redis} />
                <StatusDot label="MCP" status={health.mcp} />
              </div>
            )}

            <button
              type="button"
              onClick={() => setKnowledgeOpen(true)}
              className="inline-flex items-center gap-1.5 rounded-lg border border-white/10 bg-[#0d182b] px-2.5 py-1.5 text-xs font-medium text-slate-200 transition hover:border-[#0ac8b9]/50 hover:text-[#5eead4]"
            >
              <Database className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">知识库</span>
            </button>

            {user ? (
              <div className="flex items-center gap-1.5 rounded-lg border border-[#c8aa6e]/30 bg-[#0d182b] px-2.5 py-1.5 text-xs">
                <Shield className="h-3.5 w-3.5 text-[#c8aa6e]" />
                <span className="max-w-[90px] truncate font-medium text-[#f0e6d2]">
                  {user.nickname || user.username}
                </span>
                {user.role === 'admin' && (
                  <span className="rounded bg-[#c8aa6e]/20 px-1 text-[10px] text-[#e6c989]">
                    Admin
                  </span>
                )}
                {health?.auth_enabled && (
                  <button
                    type="button"
                    onClick={handleLogout}
                    title="退出登录"
                    className="ml-1 text-slate-400 hover:text-rose-300"
                  >
                    <LogOut className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>
            ) : (
              <button
                type="button"
                onClick={() => setAuthModalOpen(true)}
                className="inline-flex items-center gap-1.5 rounded-lg border border-[#c8aa6e]/40 bg-[#c8aa6e]/15 px-3 py-1.5 text-xs font-semibold text-[#f0d89d] hover:bg-[#c8aa6e]/25"
              >
                <LogIn className="h-3.5 w-3.5" />
                登录
              </button>
            )}
          </div>
        </div>
      </header>

      {/* 主工作区：使用 CSS 显隐保活三个视图，切换 Tab 不丢失已生成的攻略卡片、截图与进行中的流式响应 */}
      <main className="mx-auto min-h-0 w-full max-w-[1440px] flex-1 overflow-hidden p-4">
        <div className={tab === 'chat' ? 'h-full' : 'hidden'}>
          <ChatView
            catalog={catalog}
            activeConvId={activeConvId}
            onSelectConv={setActiveConvId}
          />
        </div>
        <div className={tab === 'guide' ? 'h-full' : 'hidden'}>
          <ChampionGuideView catalog={catalog} />
        </div>
        <div className={tab === 'augment' ? 'h-full' : 'hidden'}>
          <AugmentPickView catalog={catalog} />
        </div>
      </main>

      <KnowledgeModal
        open={knowledgeOpen}
        onClose={() => setKnowledgeOpen(false)}
        user={user}
        authEnabled={Boolean(health?.auth_enabled)}
        onPatchSynced={() => void loadCatalog()}
      />

      <AuthModal
        open={authModalOpen}
        canClose={!health?.auth_enabled || Boolean(user)}
        onClose={() => setAuthModalOpen(false)}
        onSuccess={(u) => setUser(u)}
      />
    </div>
  )
}
