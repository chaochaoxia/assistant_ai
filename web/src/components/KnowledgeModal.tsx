import { useEffect, useState } from 'react'
import {
  AlertCircle,
  CheckCircle2,
  Database,
  Loader2,
  Plus,
  RefreshCw,
  Save,
  Search,
  SlidersHorizontal,
  Trash2,
  X,
} from 'lucide-react'
import { api } from '../lib/api'
import type { KnowledgeDocument, RetrievedChunk, SeasonProfile, User } from '../types/api'

function formatOptionsText(opts: { name: string; desc: string }[]): string {
  return (opts || []).map((o) => (o.desc ? `${o.name}|${o.desc}` : o.name)).join('\n')
}

function parseOptionsText(raw: string): { name: string; desc: string }[] {
  return raw
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean)
    .map((line) => {
      const idx = line.indexOf('|')
      if (idx === -1) return { name: line, desc: '' }
      return { name: line.slice(0, idx).trim(), desc: line.slice(idx + 1).trim() }
    })
    .filter((o) => o.name)
}

function formatAliasesText(aliases: Record<string, string>): string {
  return Object.entries(aliases || {})
    .map(([k, v]) => `${k}=${v}`)
    .join('\n')
}

function parseAliasesText(raw: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const line of raw.split(/\r?\n/)) {
    const trimmed = line.trim()
    if (!trimmed) continue
    const idx = trimmed.indexOf('=')
    if (idx > 0) {
      const k = trimmed.slice(0, idx).trim()
      const v = trimmed.slice(idx + 1).trim()
      if (k && v) out[k] = v
    }
  }
  return out
}

export function KnowledgeModal({
  open,
  onClose,
  user,
  authEnabled,
  season,
  onSeasonUpdated,
  onPatchSynced,
}: {
  open: boolean
  onClose: () => void
  user: User | null
  authEnabled: boolean
  season: SeasonProfile
  onSeasonUpdated: (next: SeasonProfile) => void
  onPatchSynced: () => void
}) {
  const [modalTab, setModalTab] = useState<'kb' | 'season'>('kb')
  const [docs, setDocs] = useState<KnowledgeDocument[]>([])
  const [loading, setLoading] = useState(false)
  const [syncing, setSyncing] = useState(false)
  const [searchQuery, setSearchQuery] = useState('')
  const [searchHits, setSearchHits] = useState<RetrievedChunk[]>([])
  const [searching, setSearching] = useState(false)
  const [showAdd, setShowAdd] = useState(false)
  const [noteTitle, setNoteTitle] = useState('')
  const [noteContent, setNoteContent] = useState('')
  const [noteVis, setNoteVis] = useState<'private' | 'public'>('private')
  const [submitting, setSubmitting] = useState(false)
  const [banner, setBanner] = useState<{ type: 'ok' | 'err'; text: string } | null>(null)

  // 大版本赛季配置状态（仅管理员可见）
  const [seasons, setSeasons] = useState<SeasonProfile[]>([])
  const [loadingSeasons, setLoadingSeasons] = useState(false)
  const [savingSeason, setSavingSeason] = useState(false)
  const [editVersion, setEditVersion] = useState(season.version)
  const [editSeasonName, setEditSeasonName] = useState(season.season_name)
  const [editAppTitle, setEditAppTitle] = useState(season.app_title)
  const [editChatTitle, setEditChatTitle] = useState(season.chat_title)
  const [editMechLabel, setEditMechLabel] = useState(season.mechanic_label)
  const [editMechDesc, setEditMechDesc] = useState(season.mechanic_desc)
  const [editMechOptions, setEditMechOptions] = useState(formatOptionsText(season.mechanic_options))
  const [editMechAliases, setEditMechAliases] = useState(formatAliasesText(season.mechanic_aliases))
  const [editRemoved, setEditRemoved] = useState((season.removed_augments || []).join('、'))
  const [editExtraRules, setEditExtraRules] = useState(season.extra_rules || '')
  const [editQuickPrompts, setEditQuickPrompts] = useState((season.quick_prompts || []).join('\n'))

  const isAdmin = !authEnabled || user?.role === 'admin'

  const fillSeasonForm = (sp: SeasonProfile) => {
    setEditVersion(sp.version)
    setEditSeasonName(sp.season_name || '')
    setEditAppTitle(sp.app_title || '')
    setEditChatTitle(sp.chat_title || '')
    setEditMechLabel(sp.mechanic_label || '')
    setEditMechDesc(sp.mechanic_desc || '')
    setEditMechOptions(formatOptionsText(sp.mechanic_options || []))
    setEditMechAliases(formatAliasesText(sp.mechanic_aliases || {}))
    setEditRemoved((sp.removed_augments || []).join('、'))
    setEditExtraRules(sp.extra_rules || '')
    setEditQuickPrompts((sp.quick_prompts || []).join('\n'))
  }

  const loadDocs = async () => {
    setLoading(true)
    try {
      const res = await api.listKnowledgeDocs()
      setDocs(res.items || [])
    } catch (err) {
      setBanner({ type: 'err', text: err instanceof Error ? err.message : '加载知识库失败' })
    } finally {
      setLoading(false)
    }
  }

  const loadSeasons = async () => {
    if (!isAdmin) return
    setLoadingSeasons(true)
    try {
      const res = await api.listSeasons()
      const list = res.items || []
      setSeasons(list)
      const active = list.find((x) => x.is_active) || list[0]
      if (active) fillSeasonForm(active)
    } catch (err) {
      setBanner({ type: 'err', text: err instanceof Error ? err.message : '加载赛季配置失败' })
    } finally {
      setLoadingSeasons(false)
    }
  }

  useEffect(() => {
    if (open) {
      setBanner(null)
      void loadDocs()
      if (isAdmin) {
        void loadSeasons()
      } else {
        setModalTab('kb')
      }
    }
  }, [open, isAdmin])

  if (!open) return null

  const handleSaveSeason = async (activateNow: boolean) => {
    const ver = editVersion.trim()
    if (!ver) {
      setBanner({ type: 'err', text: '请先填写大版本号（如 4.0 或 5.0）' })
      return
    }
    setSavingSeason(true)
    setBanner(null)
    try {
      const saved = await api.saveSeason(ver, {
        season_name: editSeasonName.trim(),
        app_title: editAppTitle.trim() || `海克斯大乱斗 ${ver} AI 攻略助手`,
        chat_title: editChatTitle.trim() || `海克斯大乱斗 ${ver} 实战对话助手`,
        mechanic_label: editMechLabel.trim(),
        mechanic_desc: editMechDesc.trim(),
        mechanic_options: parseOptionsText(editMechOptions),
        mechanic_aliases: parseAliasesText(editMechAliases),
        removed_augments: editRemoved
          .split(/[,，、\r\n]+/)
          .map((s) => s.trim())
          .filter(Boolean),
        extra_rules: editExtraRules.trim(),
        quick_prompts: editQuickPrompts
          .split(/\r?\n/)
          .map((s) => s.trim())
          .filter(Boolean),
        activate: activateNow,
      })
      if (saved.is_active) {
        onSeasonUpdated(saved)
      }
      setBanner({
        type: 'ok',
        text: saved.is_active
          ? `大版本 ${saved.version} 已保存并立即生效`
          : `大版本 ${saved.version} 草稿已保存`,
      })
      await loadSeasons()
      fillSeasonForm(saved)
    } catch (err) {
      setBanner({ type: 'err', text: err instanceof Error ? err.message : '保存赛季配置失败' })
    } finally {
      setSavingSeason(false)
    }
  }

  const handleActivateSeason = async (ver: string) => {
    setSavingSeason(true)
    setBanner(null)
    try {
      const activated = await api.activateSeason(ver)
      onSeasonUpdated(activated)
      setBanner({
        type: 'ok',
        text: `已切换到大版本 ${activated.version}（${activated.app_title}）`,
      })
      await loadSeasons()
      fillSeasonForm(activated)
    } catch (err) {
      setBanner({ type: 'err', text: err instanceof Error ? err.message : '切换激活赛季失败' })
    } finally {
      setSavingSeason(false)
    }
  }

  const handleCreateDraft = () => {
    setEditVersion('5.0')
    setEditSeasonName('')
    setEditAppTitle('海克斯大乱斗 5.0 AI 攻略助手')
    setEditChatTitle('海克斯大乱斗 5.0 实战对话助手')
    setEditMechLabel('')
    setEditMechDesc('')
    setEditMechOptions('')
    setEditMechAliases('')
    setEditRemoved('')
    setEditExtraRules('')
    setEditQuickPrompts(
      [
        '当前最新版本 S 级胜率最高的前 5 名英雄是谁？',
        '卡莎拿到核心棱彩海克斯后怎么出装？',
        '5.0 新版本有哪些最强势的海克斯联动套路？',
        '当前版本有哪些已经移除的旧海克斯要注意避坑？',
      ].join('\n'),
    )
    setBanner(null)
  }

  const handleSyncPatch = async () => {
    setSyncing(true)
    setBanner(null)
    try {
      const res = await api.syncPatch()
      setBanner({
        type: 'ok',
        text: `版本同步完成：当前游戏版本 ${res.patch}，已清理旧版本过期攻略 ${res.stale_marked} 条`,
      })
      onPatchSynced()
      void loadDocs()
    } catch (err) {
      setBanner({ type: 'err', text: err instanceof Error ? err.message : '版本同步失败' })
    } finally {
      setSyncing(false)
    }
  }

  const handleSearch = async () => {
    if (!searchQuery.trim()) return
    setSearching(true)
    setBanner(null)
    try {
      const res = await api.searchKnowledge(searchQuery.trim(), 5)
      setSearchHits(res.items || [])
    } catch (err) {
      setBanner({ type: 'err', text: err instanceof Error ? err.message : '检索失败' })
    } finally {
      setSearching(false)
    }
  }

  const handleIngest = async () => {
    if (!noteTitle.trim() || !noteContent.trim()) return
    setSubmitting(true)
    setBanner(null)
    try {
      await api.ingestKnowledgeDoc({
        title: noteTitle.trim(),
        content: noteContent.trim(),
        visibility: isAdmin ? noteVis : 'private',
      })
      setNoteTitle('')
      setNoteContent('')
      setShowAdd(false)
      setBanner({ type: 'ok', text: '笔记已保存并同步到攻略知识库' })
      void loadDocs()
    } catch (err) {
      setBanner({ type: 'err', text: err instanceof Error ? err.message : '导入失败' })
    } finally {
      setSubmitting(false)
    }
  }

  const handleDelete = async (id: string) => {
    try {
      await api.deleteKnowledgeDoc(id)
      setDocs((prev) => prev.filter((d) => d.id !== id))
    } catch (err) {
      setBanner({ type: 'err', text: err instanceof Error ? err.message : '仅可删除自己的私有文档' })
    }
  }

  return (
    <div
      onClick={onClose}
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-2.5 backdrop-blur-sm sm:p-4"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="hex-card flex max-h-[90dvh] w-full max-w-3xl flex-col rounded-2xl shadow-2xl"
      >
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[#c8aa6e]/20 px-3.5 py-3 sm:px-5 sm:py-4">
          <div className="flex flex-wrap items-center gap-2">
            <Database className="h-4 w-4 text-[#0ac8b9] sm:h-5 sm:w-5" />
            <h3 className="text-sm font-bold text-[#f0e6d2] sm:text-base">知识库与版本中心</h3>
            {isAdmin && (
              <div className="ml-1 inline-flex rounded-lg border border-white/10 bg-[#081120] p-0.5 text-xs">
                <button
                  type="button"
                  onClick={() => {
                    setModalTab('kb')
                    setBanner(null)
                  }}
                  className={`rounded-md px-2.5 py-1 font-medium transition ${
                    modalTab === 'kb'
                      ? 'bg-[#0ac8b9]/20 text-[#5eead4]'
                      : 'text-slate-400 hover:text-white'
                  }`}
                >
                  知识库
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setModalTab('season')
                    setBanner(null)
                  }}
                  className={`inline-flex items-center gap-1 rounded-md px-2.5 py-1 font-medium transition ${
                    modalTab === 'season'
                      ? 'bg-[#c8aa6e]/20 text-[#f0d89d]'
                      : 'text-slate-400 hover:text-white'
                  }`}
                >
                  <SlidersHorizontal className="h-3 w-3" />
                  大版本配置 ({season.version})
                </button>
              </div>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-1.5 sm:gap-2">
            {modalTab === 'kb' && isAdmin && (
              <button
                type="button"
                onClick={() => void handleSyncPatch()}
                disabled={syncing}
                className="inline-flex items-center gap-1 rounded-lg border border-[#0ac8b9]/50 bg-[#0ac8b9]/15 px-2.5 py-1.5 text-xs font-semibold text-[#5eead4] hover:bg-[#0ac8b9]/25 disabled:opacity-50 sm:gap-1.5 sm:px-3"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${syncing ? 'animate-spin' : ''}`} />
                同步版本
              </button>
            )}
            {modalTab === 'kb' && (
              <button
                type="button"
                onClick={() => setShowAdd((v) => !v)}
                className="inline-flex items-center gap-1 rounded-lg border border-[#c8aa6e]/40 bg-[#c8aa6e]/15 px-2.5 py-1.5 text-xs font-semibold text-[#f0d89d] hover:bg-[#c8aa6e]/25 sm:px-3"
              >
                <Plus className="h-3.5 w-3.5" />
                新增笔记
              </button>
            )}
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg p-1 text-slate-400 hover:bg-white/10 hover:text-white"
            >
              <X className="h-5 w-5" />
            </button>
          </div>
        </div>

        <div className="min-h-0 flex-1 space-y-4 overflow-y-auto p-3.5 sm:p-5">
          {banner && (
            <div
              className={`flex items-center gap-2 rounded-xl border px-3.5 py-2.5 text-xs ${
                banner.type === 'ok'
                  ? 'border-emerald-500/40 bg-emerald-950/35 text-emerald-200'
                  : 'border-rose-500/40 bg-rose-950/35 text-rose-200'
              }`}
            >
              <AlertCircle className="h-4 w-4 shrink-0" />
              <span>{banner.text}</span>
            </div>
          )}

          {modalTab === 'season' && isAdmin ? (
            <div className="space-y-4">
              {/* 已配置赛季版本列表 + 一键切换 */}
              <div className="rounded-xl border border-[#c8aa6e]/25 bg-[#081222] p-3.5">
                <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2">
                  <span className="text-xs font-semibold text-[#c8aa6e]">
                    已配置大版本（修改或切换后，页面标题、赛季机制与攻略规则即时生效）
                  </span>
                  <button
                    type="button"
                    onClick={handleCreateDraft}
                    className="inline-flex items-center gap-1 rounded-lg border border-[#0ac8b9]/45 bg-[#0ac8b9]/15 px-2.5 py-1 text-xs font-semibold text-[#5eead4] hover:bg-[#0ac8b9]/25"
                  >
                    <Plus className="h-3.5 w-3.5" />
                    新建大版本 (如 5.0)
                  </button>
                </div>

                {loadingSeasons ? (
                  <div className="flex items-center gap-2 py-2 text-xs text-slate-400">
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    加载赛季配置...
                  </div>
                ) : (
                  <div className="flex flex-wrap gap-2">
                    {seasons.map((sp) => (
                      <div
                        key={sp.version}
                        className={`inline-flex items-center gap-2 rounded-xl border px-3 py-1.5 text-xs ${
                          sp.version === editVersion
                            ? 'border-[#0ac8b9] bg-[#0e263b] text-[#f0e6d2]'
                            : 'border-white/10 bg-[#0d192c] text-slate-300'
                        }`}
                      >
                        <button
                          type="button"
                          onClick={() => fillSeasonForm(sp)}
                          className="inline-flex items-center gap-1.5 font-semibold"
                        >
                          <span>{sp.version}</span>
                          {sp.season_name && <span className="text-slate-400">({sp.season_name})</span>}
                        </button>
                        {sp.is_active ? (
                          <span className="inline-flex items-center gap-0.5 rounded bg-emerald-500/20 px-1.5 py-0.5 text-[10px] font-semibold text-emerald-300">
                            <CheckCircle2 className="h-3 w-3" />
                            当前生效
                          </span>
                        ) : (
                          <button
                            type="button"
                            disabled={savingSeason}
                            onClick={() => void handleActivateSeason(sp.version)}
                            className="rounded bg-[#c8aa6e]/20 px-1.5 py-0.5 text-[10px] font-semibold text-[#f0d89d] hover:bg-[#c8aa6e]/35"
                          >
                            激活
                          </button>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </div>

              {/* 赛季参数表单 */}
              <div className="space-y-3 rounded-xl border border-white/10 bg-[#081222] p-4 text-xs">
                <div className="grid gap-3 sm:grid-cols-2">
                  <div>
                    <label className="mb-1 block text-[#c8aa6e]">大版本号 *</label>
                    <input
                      value={editVersion}
                      onChange={(e) => setEditVersion(e.target.value)}
                      placeholder="例如：4.0 或 5.0"
                      className="w-full rounded-lg border border-white/10 bg-[#0e1b30] px-3 py-2 text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[#c8aa6e]">赛季主题副标题（可选）</label>
                    <input
                      value={editSeasonName}
                      onChange={(e) => setEditSeasonName(e.target.value)}
                      placeholder="例如：音乐季 / 符文纪元"
                      className="w-full rounded-lg border border-white/10 bg-[#0e1b30] px-3 py-2 text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[#c8aa6e]">站点主标题（顶栏 & 浏览器标签）</label>
                    <input
                      value={editAppTitle}
                      onChange={(e) => setEditAppTitle(e.target.value)}
                      placeholder="海克斯大乱斗 5.0 AI 攻略助手"
                      className="w-full rounded-lg border border-white/10 bg-[#0e1b30] px-3 py-2 text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[#c8aa6e]">实战对话欢迎页标题</label>
                    <input
                      value={editChatTitle}
                      onChange={(e) => setEditChatTitle(e.target.value)}
                      placeholder="海克斯大乱斗 5.0 实战对话助手"
                      className="w-full rounded-lg border border-white/10 bg-[#0e1b30] px-3 py-2 text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[#c8aa6e]">赛季专属机制标题（留空则隐藏）</label>
                    <input
                      value={editMechLabel}
                      onChange={(e) => setEditMechLabel(e.target.value)}
                      placeholder="例如：4.0 乐队机制 / 5.0 阵营羁绊"
                      className="w-full rounded-lg border border-white/10 bg-[#0e1b30] px-3 py-2 text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[#c8aa6e]">机制简介（用于攻略与对话分析）</label>
                    <input
                      value={editMechDesc}
                      onChange={(e) => setEditMechDesc(e.target.value)}
                      placeholder="例如：八大音乐乐队全局机制"
                      className="w-full rounded-lg border border-white/10 bg-[#0e1b30] px-3 py-2 text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
                    />
                  </div>
                </div>

                <div className="grid gap-3 sm:grid-cols-2">
                  <div>
                    <label className="mb-1 block text-[#c8aa6e]">
                      赛季机制选项（每行「名称|说明」，清空则隐藏前端选区）
                    </label>
                    <textarea
                      rows={4}
                      value={editMechOptions}
                      onChange={(e) => setEditMechOptions(e.target.value)}
                      placeholder={'K/DA|抢卡与高频刷新乐队\n五杀摇滚|单技能极效强化乐队'}
                      className="w-full rounded-lg border border-white/10 bg-[#0e1b30] p-2.5 text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[#c8aa6e]">
                      机制简称/外号映射（每行「别名=标准名」）
                    </label>
                    <textarea
                      rows={4}
                      value={editMechAliases}
                      onChange={(e) => setEditMechAliases(e.target.value)}
                      placeholder={'五杀=五杀摇滚\nkda=K/DA'}
                      className="w-full rounded-lg border border-white/10 bg-[#0e1b30] p-2.5 text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
                    />
                  </div>
                </div>

                <div>
                  <label className="mb-1 block text-[#c8aa6e]">
                    当前版本已移除海克斯避坑清单（顿号 / 逗号 / 换行分隔）
                  </label>
                  <input
                    value={editRemoved}
                    onChange={(e) => setEditRemoved(e.target.value)}
                    placeholder="暴击飞弹、位面转移、空投熊、大招工具人"
                    className="w-full rounded-lg border border-white/10 bg-[#0e1b30] px-3 py-2 text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
                  />
                </div>

                <div>
                  <label className="mb-1 block text-[#c8aa6e]">
                    赛季特别攻略规则（可选，自动生效于全部攻略与对话回答）
                  </label>
                  <textarea
                    rows={2}
                    value={editExtraRules}
                    onChange={(e) => setEditExtraRules(e.target.value)}
                    placeholder="例如：5.0 新增双棱彩连选机制，请优先评估连选收益..."
                    className="w-full rounded-lg border border-white/10 bg-[#0e1b30] p-2.5 text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
                  />
                </div>

                <div>
                  <label className="mb-1 block text-[#c8aa6e]">对话首页快捷提问（每行一条）</label>
                  <textarea
                    rows={3}
                    value={editQuickPrompts}
                    onChange={(e) => setEditQuickPrompts(e.target.value)}
                    className="w-full rounded-lg border border-white/10 bg-[#0e1b30] p-2.5 text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
                  />
                </div>

                <div className="flex flex-wrap justify-end gap-2 pt-1">
                  <button
                    type="button"
                    disabled={savingSeason}
                    onClick={() => void handleSaveSeason(false)}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-white/15 bg-white/5 px-3.5 py-2 text-xs font-semibold text-slate-200 hover:bg-white/10 disabled:opacity-50"
                  >
                    仅保存草稿
                  </button>
                  <button
                    type="button"
                    disabled={savingSeason}
                    onClick={() => void handleSaveSeason(true)}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-gradient-to-r from-[#0ac8b9] to-[#0891b2] px-4 py-2 text-xs font-bold text-[#04101c] hover:brightness-110 disabled:opacity-50"
                  >
                    {savingSeason ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Save className="h-3.5 w-3.5" />
                    )}
                    保存并立即热生效
                  </button>
                </div>
              </div>
            </div>
          ) : (
            <>

          {showAdd && (
            <div className="space-y-2.5 rounded-xl border border-[#c8aa6e]/30 bg-[#081222] p-4">
              <div className="flex flex-wrap items-center gap-2">
                <input
                  value={noteTitle}
                  onChange={(e) => setNoteTitle(e.target.value)}
                  placeholder="文档标题（如：我的大乱斗套路笔记）"
                  className="flex-1 rounded-lg border border-white/10 bg-[#0e1b30] px-3 py-2 text-xs text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
                />
                {isAdmin && (
                  <select
                    value={noteVis}
                    onChange={(e) => setNoteVis(e.target.value as 'private' | 'public')}
                    className="rounded-lg border border-white/10 bg-[#0e1b30] px-2.5 py-2 text-xs text-[#f0e6d2] outline-none"
                  >
                    <option value="private">私有笔记</option>
                    <option value="public">公共静态库（管理员）</option>
                  </select>
                )}
              </div>
              <textarea
                value={noteContent}
                onChange={(e) => setNoteContent(e.target.value)}
                rows={4}
                    placeholder="输入你的大乱斗攻略或套路笔记（支持分段标题）..."
                    className="w-full rounded-lg border border-white/10 bg-[#0e1b30] p-3 text-xs text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
                  />
                  <div className="flex justify-end gap-2">
                    <button
                      type="button"
                      onClick={() => setShowAdd(false)}
                      className="rounded-lg px-3 py-1.5 text-xs text-slate-400 hover:text-white"
                    >
                      取消
                    </button>
                    <button
                      type="button"
                      disabled={submitting}
                      onClick={() => void handleIngest()}
                      className="inline-flex items-center gap-1.5 rounded-lg bg-[#0ac8b9] px-4 py-1.5 text-xs font-bold text-[#04101c] disabled:opacity-50"
                    >
                      {submitting && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                      保存入库
                    </button>
                  </div>
                </div>
              )}

              {/* 知识库快速检索 */}
              <div className="rounded-xl border border-white/10 bg-[#081222] p-3.5">
                <div className="mb-2 text-xs font-semibold text-[#c8aa6e]">
                  知识库快速检索
                </div>
                <div className="flex gap-2">
                  <input
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') void handleSearch()
                    }}
                    placeholder="搜索海克斯、装备或攻略笔记（如：装甲冲击 秘术冲拳）"
                    className="flex-1 rounded-lg border border-white/10 bg-[#0e1b30] px-3 py-2 text-xs text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
                  />
                  <button
                    type="button"
                    disabled={searching}
                    onClick={() => void handleSearch()}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-[#0ac8b9]/50 bg-[#0ac8b9]/15 px-3.5 py-2 text-xs font-semibold text-[#5eead4]"
                  >
                    {searching ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Search className="h-3.5 w-3.5" />}
                    搜索
                  </button>
                </div>
                {searchHits.length > 0 && (
                  <div className="mt-3 space-y-2">
                    {searchHits.map((ch) => (
                      <div
                        key={ch.id}
                        className="rounded-lg border border-white/5 bg-[#0e1b30] p-2.5 text-xs"
                      >
                        <div className="flex items-center justify-between gap-2">
                          <span className="font-semibold text-[#f0e6d2]">{ch.heading}</span>
                          <span className="font-mono text-[11px] text-[#0ac8b9]">
                            相关度 {Math.round(Math.min(1, Math.max(0, ch.score)) * 100)}%
                          </span>
                        </div>
                        <p className="mt-1 line-clamp-2 text-slate-400">{ch.content}</p>
                      </div>
                    ))}
                  </div>
                )}
              </div>

          {/* 文档列表 */}
          <div>
            <div className="mb-2 text-xs font-semibold text-[#c8aa6e]">
              已入库知识文档（{docs.length}）
            </div>
            {loading ? (
              <div className="flex items-center justify-center py-8 text-xs text-slate-400">
                <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
                加载中...
              </div>
            ) : (
              <div className="space-y-2">
                {docs.map((doc) => (
                  <div
                    key={doc.id}
                    className="flex items-center justify-between gap-3 rounded-xl border border-white/10 bg-[#0a1527] px-3.5 py-2.5 text-xs"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="truncate font-semibold text-[#f0e6d2]">{doc.title}</span>
                        <span
                          className={`rounded px-1.5 py-0.5 text-[10px] font-medium ${
                            doc.doc_type === 'dynamic_champion'
                              ? 'bg-cyan-500/20 text-cyan-200'
                              : doc.doc_type === 'static'
                                ? 'bg-amber-500/20 text-amber-200'
                                : 'bg-slate-600/35 text-slate-200'
                          }`}
                        >
                          {doc.doc_type === 'dynamic_champion'
                            ? `动态英雄 ${doc.patch_version || ''}`
                            : doc.doc_type === 'static'
                              ? '静态基础库'
                              : '私有笔记'}
                        </span>
                        <span
                          className={`rounded px-1.5 py-0.5 text-[10px] ${
                            doc.status === 'ready'
                              ? 'bg-emerald-500/15 text-emerald-300'
                              : 'bg-rose-500/20 text-rose-300'
                          }`}
                        >
                          {doc.status === 'ready' ? '已生效' : doc.status}
                        </span>
                      </div>
                      <div className="mt-1 text-[11px] text-slate-400">
                        段落数：{doc.chunk_count} · {doc.visibility === 'public' ? '公开' : '仅自己可见'}
                      </div>
                    </div>
                    {doc.visibility === 'private' && (
                      <button
                        type="button"
                        onClick={() => void handleDelete(doc.id)}
                        className="rounded-lg p-1.5 text-slate-400 hover:bg-rose-500/20 hover:text-rose-300"
                        title="删除私有文档"
                      >
                        <Trash2 className="h-4 w-4" />
                      </button>
                    )}
                  </div>
                ))}
              </div>
            )}
          </div>
            </>
          )}
        </div>
      </div>
    </div>
  )
}
