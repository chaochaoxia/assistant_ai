import { useEffect, useState } from 'react'
import {
  AlertCircle,
  Database,
  Loader2,
  Plus,
  RefreshCw,
  Search,
  Trash2,
  X,
} from 'lucide-react'
import { api } from '../lib/api'
import type { KnowledgeDocument, RetrievedChunk, User } from '../types/api'

export function KnowledgeModal({
  open,
  onClose,
  user,
  authEnabled,
  onPatchSynced,
}: {
  open: boolean
  onClose: () => void
  user: User | null
  authEnabled: boolean
  onPatchSynced: () => void
}) {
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

  const isAdmin = !authEnabled || user?.role === 'admin'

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

  useEffect(() => {
    if (open) {
      setBanner(null)
      void loadDocs()
    }
  }, [open])

  if (!open) return null

  const handleSyncPatch = async () => {
    setSyncing(true)
    setBanner(null)
    try {
      const res = await api.syncPatch()
      setBanner({
        type: 'ok',
        text: `版本同步完成：当前线上 Patch ${res.patch}，淘汰旧版本动态文档 ${res.stale_marked} 条`,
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
      setBanner({ type: 'ok', text: '文档已切分向量化并写入本地 pgvector 知识库' })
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
          <div className="flex items-center gap-2">
            <Database className="h-4 w-4 text-[#0ac8b9] sm:h-5 sm:w-5" />
            <h3 className="text-sm font-bold text-[#f0e6d2] sm:text-base">混合 RAG 知识库与版本管理</h3>
          </div>
          <div className="flex flex-wrap items-center gap-1.5 sm:gap-2">
            {isAdmin && (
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
            <button
              type="button"
              onClick={() => setShowAdd((v) => !v)}
              className="inline-flex items-center gap-1 rounded-lg border border-[#c8aa6e]/40 bg-[#c8aa6e]/15 px-2.5 py-1.5 text-xs font-semibold text-[#f0d89d] hover:bg-[#c8aa6e]/25 sm:px-3"
            >
              <Plus className="h-3.5 w-3.5" />
              新增笔记
            </button>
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
                placeholder="支持 Markdown 标题分段（## / ###）..."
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
                  向量化入库
                </button>
              </div>
            </div>
          )}

          {/* 混合检索调试 */}
          <div className="rounded-xl border border-white/10 bg-[#081222] p-3.5">
            <div className="mb-2 text-xs font-semibold text-[#c8aa6e]">
              混合检索调试（pgvector 语义 + pg_trgm 关键词 RRF）
            </div>
            <div className="flex gap-2">
              <input
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') void handleSearch()
                }}
                placeholder="输入专有名词测试召回（如：装甲冲击 秘术冲拳）"
                className="flex-1 rounded-lg border border-white/10 bg-[#0e1b30] px-3 py-2 text-xs text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
              />
              <button
                type="button"
                disabled={searching}
                onClick={() => void handleSearch()}
                className="inline-flex items-center gap-1.5 rounded-lg border border-[#0ac8b9]/50 bg-[#0ac8b9]/15 px-3.5 py-2 text-xs font-semibold text-[#5eead4]"
              >
                {searching ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Search className="h-3.5 w-3.5" />}
                检索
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
                        score {ch.score.toFixed(3)}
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
                          {doc.status}
                        </span>
                      </div>
                      <div className="mt-1 text-[11px] text-slate-400">
                        分块数：{doc.chunk_count} · 权限：{doc.visibility}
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
        </div>
      </div>
    </div>
  )
}
