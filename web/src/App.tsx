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
import type {
  AssetCatalog,
  GuestQuotaStatus,
  HealthStatus,
  ModelCatalog,
  SeasonProfile,
  User,
} from './types/api'

const DEFAULT_SEASON_PROFILE: SeasonProfile = {
  version: '4.0',
  season_name: '音乐季',
  app_title: '海克斯大乱斗 4.0 AI 攻略助手',
  chat_title: '海克斯大乱斗 4.0 实战对话助手',
  mechanic_label: '4.0 乐队机制',
  mechanic_desc: '八大音乐乐队全局机制',
  mechanic_options: [
    { name: 'K/DA', desc: '抢卡与高频刷新乐队' },
    { name: '真实伤害', desc: '锻造器与属性成长乐队' },
    { name: '五杀摇滚', desc: '单技能极效强化乐队' },
    { name: '命令行', desc: '海克斯升阶与质变乐队' },
    { name: '太空律动', desc: '开局经济与滚雪球乐队' },
    { name: '心之钢', desc: '心之钢贴纸叠层乐队' },
    { name: '咖啡甜心', desc: '血包续航与移速乐队' },
    { name: '小蜜蜂', desc: '蜂蜜召唤与弹射乐队' },
  ],
  mechanic_aliases: {},
  removed_augments: ['暴击飞弹', '位面转移', '空投熊', '大招工具人'],
  extra_rules: '',
  quick_prompts: [
    '当前最新版本 S 级胜率最高的前 5 名英雄是谁？',
    '卡莎拿到秘术冲拳后，海克斯联动和核心装备怎么出？',
    '厄加特拿到黄金海克斯「装甲冲击」怎么转纯护甲核弹流？',
    '当前版本有哪些已经移除的旧海克斯要注意避坑？',
  ],
  is_active: true,
}

const DEFAULT_MODEL_CATALOG: ModelCatalog = {
  default_chat_model: 'chase-spark',
  default_guide_model: 'chase-spark',
  vision_model: 'chase-spark',
  models: [
    {
      id: 'chase-spark',
      label: 'Chase-Spark',
      supports_vision: true,
      description: '极速响应，适合快速问答、攻略与截图识图',
    },
    {
      id: 'chase-nova',
      label: 'Chase-Nova',
      supports_vision: true,
      description: '旗舰综合，擅长复杂局势分析与截图识图',
    },
  ],
}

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
  const [modelCatalog, setModelCatalog] = useState<ModelCatalog>(DEFAULT_MODEL_CATALOG)
  const [season, setSeason] = useState<SeasonProfile>(DEFAULT_SEASON_PROFILE)
  const [health, setHealth] = useState<HealthStatus | null>(null)
  const [user, setUser] = useState<User | null>(null)
  const [guestQuota, setGuestQuota] = useState<GuestQuotaStatus | null>(null)
  const [authModalOpen, setAuthModalOpen] = useState(false)
  const [authPromptMessage, setAuthPromptMessage] = useState('')
  const [knowledgeOpen, setKnowledgeOpen] = useState(false)

  const catalog = useMemo(() => new CatalogIndex(rawCatalog), [rawCatalog])

  const refreshGuestQuota = useCallback(async () => {
    try {
      const q = await api.getGuestQuota()
      setGuestQuota(q)
    } catch {
      // 忽略网络或未就绪时的额度查询失败
    }
  }, [])

  const openLoginModal = useCallback((reason = '') => {
    setAuthPromptMessage(reason)
    setAuthModalOpen(true)
  }, [])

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
    api
      .getModels()
      .then((mc) => {
        if (mc && mc.models && mc.models.length > 0) {
          setModelCatalog(mc)
        }
      })
      .catch(() => {})
    api
      .getActiveSeason()
      .then((sp) => {
        if (sp && sp.version) {
          setSeason(sp)
        }
      })
      .catch(() => {})
    try {
      const h = await api.getHealth()
      setHealth(h)
      if (!h.auth_enabled) {
        setGuestQuota(null)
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
          setGuestQuota(null)
        } catch {
          // Token 已过期或失效时静默清除，允许游客继续免登录体验
          setToken('')
          setUser(null)
          void refreshGuestQuota()
        }
      } else {
        // 免登录直接体验，拉取游客剩余免费体验次数
        void refreshGuestQuota()
      }
    } catch {
      // 后端未启动时允许页面打开
    }
  }, [loadCatalog, refreshGuestQuota])

  useEffect(() => {
    void bootstrap()
  }, [bootstrap])

  useEffect(() => {
    if (season.app_title) {
      document.title = season.app_title
    }
  }, [season.app_title])

  const handleLogout = () => {
    setToken('')
    setUser(null)
    setActiveConvId('')
    setAuthModalOpen(false)
    if (health?.auth_enabled) {
      void refreshGuestQuota()
    }
  }

  const isGuest = Boolean(health?.auth_enabled && !user)

  return (
    <div className="flex h-[100dvh] flex-col overflow-hidden">
      {/* 顶部海克斯科技导航栏（兼容刘海屏/灵动岛安全区，移动端单行精简） */}
      <header className="safe-top shrink-0 border-b border-[#c8aa6e]/25 bg-[#070f1d]/95 px-3 pb-2 backdrop-blur sm:px-4 sm:py-2.5">
        <div className="mx-auto flex max-w-[1440px] items-center justify-between gap-2 sm:gap-3">
          {/* 左侧品牌 */}
          <div className="flex min-w-0 items-center gap-2 sm:gap-3">
            <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl border border-[#c8aa6e]/50 bg-gradient-to-br from-[#0ac8b9]/25 to-[#c8aa6e]/20 shadow-inner sm:h-9 sm:w-9">
              <Sparkles className="h-4 w-4 text-[#0ac8b9] sm:h-5 sm:w-5" />
            </div>
            <div className="min-w-0">
              <div className="flex items-center gap-1.5 sm:gap-2">
                <h1 className="truncate text-sm font-bold tracking-wide text-[#f0e6d2] sm:text-base">
                  {season.app_title || `海克斯大乱斗 ${season.version} AI 攻略助手`}
                </h1>
                {rawCatalog.patch && (
                  <span className="shrink-0 rounded border border-[#c8aa6e]/45 bg-[#c8aa6e]/12 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-[#e6c989]">
                    {rawCatalog.patch}
                  </span>
                )}
              </div>
              <div className="hidden text-[11px] text-slate-400 lg:block">
                实时版本数据 + 专属图文攻略引擎
              </div>
            </div>
          </div>

          {/* 桌面/平板端中央三大主功能切换（手机端移至底部原生 Tab 栏） */}
          <nav className="hidden items-center gap-1 rounded-xl border border-[#c8aa6e]/25 bg-[#0a1426] p-1 md:flex">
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
              海克斯多选一
            </button>
          </nav>

          {/* 右侧状态 + 知识库 + 账号 */}
          <div className="flex shrink-0 items-center gap-1.5 sm:gap-2">
            {health && (
              <div className="hidden items-center gap-1.5 xl:flex">
                <StatusDot label="知识库" status={health.database} />
                <StatusDot label="高速缓存" status={health.redis} />
                <StatusDot label="实时榜单" status={health.mcp} />
              </div>
            )}

            <button
              type="button"
              onClick={() => {
                if (isGuest) {
                  openLoginModal('登录后即可管理个人攻略笔记与检索知识库')
                  return
                }
                setKnowledgeOpen(true)
              }}
              aria-label="知识库管理"
              className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-white/10 bg-[#0d182b] px-2 text-xs font-medium text-slate-200 transition hover:border-[#0ac8b9]/50 hover:text-[#5eead4] sm:h-auto sm:px-2.5 sm:py-1.5"
            >
              <Database className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">知识库</span>
            </button>

            {user ? (
              <div className="flex h-8 items-center gap-1 rounded-lg border border-[#c8aa6e]/30 bg-[#0d182b] px-2 text-xs sm:h-auto sm:gap-1.5 sm:px-2.5 sm:py-1.5">
                <Shield className="h-3.5 w-3.5 shrink-0 text-[#c8aa6e]" />
                <span className="max-w-[56px] truncate font-medium text-[#f0e6d2] sm:max-w-[90px]">
                  {user.nickname || user.username}
                </span>
                {user.role === 'admin' && (
                  <span className="hidden rounded bg-[#c8aa6e]/20 px-1 text-[10px] text-[#e6c989] sm:inline">
                    Admin
                  </span>
                )}
                {health?.auth_enabled && (
                  <button
                    type="button"
                    onClick={handleLogout}
                    title="退出登录"
                    className="ml-0.5 text-slate-400 hover:text-rose-300"
                  >
                    <LogOut className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>
            ) : (
              <button
                type="button"
                onClick={() => openLoginModal('')}
                className="inline-flex h-8 items-center gap-1 rounded-lg border border-[#c8aa6e]/40 bg-[#c8aa6e]/15 px-2.5 text-xs font-semibold text-[#f0d89d] hover:bg-[#c8aa6e]/25 sm:h-auto sm:gap-1.5 sm:px-3 sm:py-1.5"
              >
                <LogIn className="h-3.5 w-3.5" />
                登录
              </button>
            )}
          </div>
        </div>
      </header>

      {/* 主工作区：CSS 显隐保活三个视图，切换 Tab 不丢失已生成的攻略卡片、截图与进行中的流式响应 */}
      <main className="mx-auto min-h-0 w-full max-w-[1440px] flex-1 overflow-hidden p-2 sm:p-3 lg:p-4">
        <div className={tab === 'chat' ? 'h-full' : 'hidden'}>
          <ChatView
            catalog={catalog}
            modelCatalog={modelCatalog}
            season={season}
            activeConvId={activeConvId}
            onSelectConv={setActiveConvId}
            isGuest={isGuest}
            authUserId={user?.id || ''}
            guestQuota={guestQuota}
            onRefreshGuestQuota={refreshGuestQuota}
            onRequireLogin={openLoginModal}
          />
        </div>
        <div className={tab === 'guide' ? 'h-full' : 'hidden'}>
          <ChampionGuideView
            catalog={catalog}
            season={season}
            guestQuota={guestQuota}
            onRefreshGuestQuota={refreshGuestQuota}
            onRequireLogin={openLoginModal}
          />
        </div>
        <div className={tab === 'augment' ? 'h-full' : 'hidden'}>
          <AugmentPickView
            catalog={catalog}
            guestQuota={guestQuota}
            onRefreshGuestQuota={refreshGuestQuota}
            onRequireLogin={openLoginModal}
          />
        </div>
      </main>

      {/* 手机端原生风格底部导航栏（兼容 iPhone Home Indicator / 安卓手势栏安全区） */}
      <nav className="safe-bottom grid shrink-0 grid-cols-3 border-t border-[#c8aa6e]/25 bg-[#070f1d]/98 px-2 pt-1.5 backdrop-blur md:hidden">
        <button
          type="button"
          onClick={() => setTab('chat')}
          className={`flex flex-col items-center justify-center gap-0.5 rounded-xl py-1.5 text-[11px] font-semibold transition ${
            tab === 'chat' ? 'bg-[#0ac8b9]/15 text-[#5eead4]' : 'text-slate-400'
          }`}
        >
          <MessageSquare className="h-4 w-4" />
          <span>实战对话</span>
        </button>
        <button
          type="button"
          onClick={() => setTab('guide')}
          className={`flex flex-col items-center justify-center gap-0.5 rounded-xl py-1.5 text-[11px] font-semibold transition ${
            tab === 'guide' ? 'bg-[#c8aa6e]/15 text-[#f0d89d]' : 'text-slate-400'
          }`}
        >
          <BookOpen className="h-4 w-4" />
          <span>英雄攻略</span>
        </button>
        <button
          type="button"
          onClick={() => setTab('augment')}
          className={`flex flex-col items-center justify-center gap-0.5 rounded-xl py-1.5 text-[11px] font-semibold transition ${
            tab === 'augment' ? 'bg-amber-500/15 text-amber-200' : 'text-slate-400'
          }`}
        >
          <Zap className="h-4 w-4" />
          <span>多选一</span>
        </button>
      </nav>

      <KnowledgeModal
        open={knowledgeOpen}
        onClose={() => setKnowledgeOpen(false)}
        user={user}
        authEnabled={Boolean(health?.auth_enabled)}
        season={season}
        onSeasonUpdated={(next) => {
          setSeason(next)
          void loadCatalog()
        }}
        onPatchSynced={() => void loadCatalog()}
      />

      <AuthModal
        open={authModalOpen}
        canClose={true}
        promptMessage={authPromptMessage}
        onClose={() => setAuthModalOpen(false)}
        onSuccess={(u) => {
          setUser(u)
          setGuestQuota(null)
          setAuthPromptMessage('')
          setActiveConvId('')
        }}
      />
    </div>
  )
}
