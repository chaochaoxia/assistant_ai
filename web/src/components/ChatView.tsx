import React, { useEffect, useRef, useState } from 'react'
import {
  AlertCircle,
  Check,
  ChevronDown,
  Cpu,
  Eye,
  History,
  ImagePlus,
  Loader2,
  MessageSquare,
  Pencil,
  Plus,
  Send,
  Sparkles,
  Square,
  Trash2,
  X,
} from 'lucide-react'
import { api, ApiError, CODE_GUEST_QUOTA_EXCEEDED } from '../lib/api'
import type { CatalogIndex } from '../lib/catalog'
import { formatFileSize, prepareImageForUpload } from '../lib/imageUpload'
import type {
  AugmentPickOutput,
  ChampionGuideOutput,
  Conversation,
  GuestQuotaStatus,
  Message,
  ModelCatalog,
  SeasonProfile,
} from '../types/api'
import { AugmentPickCard } from './AugmentPickCard'
import { AuthImage } from './AuthImage'
import { ChampionGuideCard } from './ChampionGuideCard'
import { ChampionAvatar } from './EntityBadge'
import { RichMarkdown } from './RichMarkdown'

interface PendingImage {
  id: string
  previewUrl: string
  fileName: string
  sizeLabel?: string
}

const FALLBACK_QUICK_PROMPTS = [
  '当前最新版本 S 级胜率最高的前 5 名英雄是谁？',
  '卡莎拿到秘术冲拳后，海克斯联动和核心装备怎么出？',
  '厄加特拿到黄金海克斯「装甲冲击」怎么转纯护甲核弹流？',
  '当前版本有哪些已经移除的旧海克斯要注意避坑？',
]

function isChampionGuide(data: unknown): data is ChampionGuideOutput {
  return Boolean(data && typeof data === 'object' && 'priority_augments' in data)
}

function isAugmentPick(data: unknown): data is AugmentPickOutput {
  return Boolean(data && typeof data === 'object' && 'best_pick' in data)
}

const CHAT_MODEL_STORAGE_KEY = 'hextech_chat_selected_model'

function formatModelLabel(raw: string | undefined, catalog: ModelCatalog): string {
  const v = (raw || '').trim().toLowerCase()
  if (!v) return ''
  const matched = catalog.models.find((m) => m.id.toLowerCase() === v)
  if (matched) return matched.label
  if (v === 'chase-spark') return 'Chase-Spark'
  if (v === 'chase-nova') return 'Chase-Nova'
  return catalog.models[0]?.label || 'Chase-Spark'
}

export function ChatView({
  catalog,
  modelCatalog,
  season,
  activeConvId,
  onSelectConv,
  isGuest,
  authUserId,
  guestQuota,
  onRefreshGuestQuota,
  onRequireLogin,
}: {
  catalog: CatalogIndex
  modelCatalog: ModelCatalog
  season: SeasonProfile
  activeConvId: string
  onSelectConv: (id: string) => void
  isGuest: boolean
  authUserId: string
  guestQuota: GuestQuotaStatus | null
  onRefreshGuestQuota: () => Promise<void>
  onRequireLogin: (reason?: string) => void
}) {
  const [conversations, setConversations] = useState<Conversation[]>([])
  const [maxConversations, setMaxConversations] = useState<number>(isGuest ? 3 : 30)
  const [messages, setMessages] = useState<Message[]>([])
  const [loadingList, setLoadingList] = useState(false)
  const [loadingMsgs, setLoadingMsgs] = useState(false)
  const [input, setInput] = useState('')
  const [selectedModel, setSelectedModel] = useState<string>(() => {
    const saved = (localStorage.getItem(CHAT_MODEL_STORAGE_KEY) || '').trim().toLowerCase()
    if (saved && modelCatalog.models.some((m) => m.id === saved)) {
      return saved
    }
    return modelCatalog.default_chat_model || 'chase-spark'
  })
  const [modelMenuOpen, setModelMenuOpen] = useState(false)
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [pendingImages, setPendingImages] = useState<PendingImage[]>([])
  const [uploadingImg, setUploadingImg] = useState(false)
  const [streaming, setStreaming] = useState(false)
  const [streamText, setStreamText] = useState('')
  const [errorMsg, setErrorMsg] = useState('')
  const [editingId, setEditingId] = useState('')
  const [editingTitle, setEditingTitle] = useState('')

  const abortRef = useRef<AbortController | null>(null)
  const bottomRef = useRef<HTMLDivElement | null>(null)
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const modelDropdownRef = useRef<HTMLDivElement | null>(null)

  const refreshConversations = async () => {
    setLoadingList(true)
    try {
      const res = await api.listConversations(40, 0)
      setConversations(res.items || [])
      if (typeof res.max_conversations === 'number' && res.max_conversations > 0) {
        setMaxConversations(res.max_conversations)
      } else {
        setMaxConversations(isGuest ? 3 : 30)
      }
    } catch {
      // 忽略异常
    } finally {
      setLoadingList(false)
    }
  }

  useEffect(() => {
    setMaxConversations(isGuest ? 3 : 30)
    void refreshConversations()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isGuest, authUserId])

  useEffect(() => {
    if (!activeConvId) {
      setMessages([])
      return
    }
    let alive = true
    setLoadingMsgs(true)
    setErrorMsg('')
    api
      .listMessages(activeConvId)
      .then((res) => {
        if (alive) setMessages(res.items || [])
      })
      .catch((err) => {
        if (alive) setErrorMsg(err instanceof Error ? err.message : '加载消息失败')
      })
      .finally(() => {
        if (alive) setLoadingMsgs(false)
      })
    return () => {
      alive = false
    }
  }, [activeConvId])

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: 'smooth' })
  }, [messages, streamText])

  // 若服务端返回的模型列表不包含本地缓存值，自动回退到服务端默认模型
  useEffect(() => {
    if (!modelCatalog.models || modelCatalog.models.length === 0) return
    const exists = modelCatalog.models.some((m) => m.id === selectedModel)
    if (!exists) {
      const next = modelCatalog.default_chat_model || modelCatalog.models[0].id
      setSelectedModel(next)
      localStorage.setItem(CHAT_MODEL_STORAGE_KEY, next)
    }
  }, [modelCatalog, selectedModel])

  // 点击外部或按 ESC 收起模型下拉框
  useEffect(() => {
    if (!modelMenuOpen) return
    const handleOutside = (e: MouseEvent) => {
      if (modelDropdownRef.current && !modelDropdownRef.current.contains(e.target as Node)) {
        setModelMenuOpen(false)
      }
    }
    const handleEsc = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setModelMenuOpen(false)
    }
    document.addEventListener('mousedown', handleOutside)
    document.addEventListener('keydown', handleEsc)
    return () => {
      document.removeEventListener('mousedown', handleOutside)
      document.removeEventListener('keydown', handleEsc)
    }
  }, [modelMenuOpen])

  const handleSelectModel = (modelId: string) => {
    setSelectedModel(modelId)
    localStorage.setItem(CHAT_MODEL_STORAGE_KEY, modelId)
    setModelMenuOpen(false)
  }

  const handleModelWheel = (e: React.WheelEvent) => {
    const list = modelCatalog.models
    if (!list || list.length <= 1 || streaming) return
    e.preventDefault()
    const idx = list.findIndex((m) => m.id === selectedModel)
    const dir = e.deltaY > 0 ? 1 : -1
    const nextIdx = (Math.max(0, idx) + dir + list.length) % list.length
    handleSelectModel(list[nextIdx].id)
  }

  const activeModelOption = modelCatalog.models.find((m) => m.id === selectedModel) || modelCatalog.models[0]
  const activeConv = conversations.find((c) => c.id === activeConvId)

  const effectiveMaxConvs = maxConversations || (isGuest ? 3 : 30)

  const handleNewConversation = async () => {
    if (conversations.length >= effectiveMaxConvs) {
      if (isGuest) {
        onRequireLogin(
          `游客最多支持创建 ${effectiveMaxConvs} 个实战会话，请登录账号解锁至 30 个会话，或删除旧会话后重试`,
        )
      } else {
        setErrorMsg(
          `实战会话数量已达上限（最多 ${effectiveMaxConvs} 个），请先删除不需要的历史会话后再新建`,
        )
      }
      return
    }
    try {
      const conv = await api.createConversation({ scene: 'chat' })
      setConversations((prev) => [conv, ...prev])
      onSelectConv(conv.id)
      setMessages([])
      setErrorMsg('')
      setDrawerOpen(false)
    } catch (err) {
      if (err instanceof ApiError && err.code === CODE_GUEST_QUOTA_EXCEEDED) {
        void refreshConversations()
        onRequireLogin(err.message)
        return
      }
      setErrorMsg(err instanceof Error ? err.message : '新建会话失败')
    }
  }

  const handleRenameSubmit = async (id: string) => {
    const title = editingTitle.trim()
    setEditingId('')
    if (!title) return
    try {
      await api.renameConversation(id, title)
      setConversations((prev) => prev.map((c) => (c.id === id ? { ...c, title } : c)))
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '重命名失败')
    }
  }

  const handleDeleteConv = async (id: string, e?: React.MouseEvent) => {
    e?.stopPropagation()
    try {
      await api.deleteConversation(id)
      setConversations((prev) => prev.filter((c) => c.id !== id))
      setErrorMsg('')
      if (activeConvId === id) {
        onSelectConv('')
        setMessages([])
      }
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '删除失败')
    }
  }

  const uploadFiles = async (files: File[]) => {
    const imageFiles = files.filter((f) => f.type.startsWith('image/'))
    if (imageFiles.length === 0) return
    const remain = Math.max(0, 3 - pendingImages.length)
    if (remain === 0) {
      setErrorMsg('单次提问最多附带 3 张游戏截图')
      return
    }
    setUploadingImg(true)
    setErrorMsg('')
    try {
      for (const rawFile of imageFiles.slice(0, remain)) {
        const prepared = await prepareImageForUpload(rawFile)
        const att = await api.uploadImage(prepared.file)
        const previewUrl = URL.createObjectURL(prepared.file)
        const sizeLabel = prepared.compressed
          ? `${formatFileSize(prepared.finalSize)} (已压缩)`
          : formatFileSize(prepared.finalSize)
        setPendingImages((prev) => [
          ...prev,
          { id: att.id, previewUrl, fileName: att.file_name, sizeLabel },
        ])
      }
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '图片上传失败')
    } finally {
      setUploadingImg(false)
    }
  }

  const handlePaste = (e: React.ClipboardEvent) => {
    const items = Array.from(e.clipboardData.items)
    const files: File[] = []
    for (const item of items) {
      if (item.kind === 'file' && item.type.startsWith('image/')) {
        const f = item.getAsFile()
        if (f) files.push(f)
      }
    }
    if (files.length > 0) {
      e.preventDefault()
      void uploadFiles(files)
    }
  }

  const handleSend = async (overrideText?: string) => {
    const content = (overrideText ?? input).trim()
    if ((!content && pendingImages.length === 0) || streaming) return

    if (guestQuota?.is_guest && guestQuota.chat.remaining <= 0) {
      onRequireLogin(
        `游客「实战对话」免费体验次数已达上限（限 ${guestQuota.chat.limit} 次），请登录或注册账号解除使用限制`,
      )
      return
    }

    setErrorMsg('')
    let targetConvId = activeConvId
    try {
      if (!targetConvId) {
        if (conversations.length >= effectiveMaxConvs) {
          if (isGuest) {
            onRequireLogin(
              `游客最多支持创建 ${effectiveMaxConvs} 个实战会话，请登录账号解锁至 30 个会话，或删除旧会话后重试`,
            )
          } else {
            setErrorMsg(
              `实战会话数量已达上限（最多 ${effectiveMaxConvs} 个），请先删除不需要的历史会话后再新建`,
            )
          }
          return
        }
        const conv = await api.createConversation({ scene: 'chat' })
        targetConvId = conv.id
        setConversations((prev) => [conv, ...prev])
        onSelectConv(conv.id)
      }
    } catch (err) {
      if (err instanceof ApiError && err.code === CODE_GUEST_QUOTA_EXCEEDED) {
        void refreshConversations()
        onRequireLogin(err.message)
        return
      }
      if (err instanceof ApiError && err.code === 40100) {
        onRequireLogin('登录状态已失效，请重新登录')
        return
      }
      setErrorMsg(err instanceof Error ? err.message : '创建会话失败')
      return
    }

    const savedPendingImages = pendingImages
    const imageIds = savedPendingImages.map((p) => p.id)
    const userTempMsg: Message = {
      id: `temp-u-${Date.now()}`,
      conversation_id: targetConvId,
      role: 'user',
      content: content || '请帮我解析这张游戏截图',
      attachments: savedPendingImages.map((p) => ({
        id: p.id,
        file_name: p.fileName,
        mime_type: 'image/png',
      })),
      created_at: new Date().toISOString(),
    }

    setMessages((prev) => [...prev, userTempMsg])
    if (!overrideText) setInput('')
    setPendingImages([])
    setStreaming(true)
    setStreamText('')

    const controller = new AbortController()
    abortRef.current = controller
    let accumulated = ''
    let actualUsedModel =
      imageIds.length > 0 && activeModelOption && !activeModelOption.supports_vision
        ? modelCatalog.vision_model
        : selectedModel

    try {
      await api.streamChatMessage(
        targetConvId,
        { content, image_ids: imageIds, model: selectedModel, stream: true },
        {
          onDelta: (delta) => {
            accumulated += delta
            setStreamText(accumulated)
          },
          onDone: (meta) => {
            if (typeof meta.model === 'string' && meta.model) {
              actualUsedModel = meta.model
            }
          },
        },
        controller.signal,
      )
      if (accumulated) {
        setMessages((prev) => [
          ...prev,
          {
            id: `temp-a-${Date.now()}`,
            conversation_id: targetConvId,
            role: 'assistant',
            content: accumulated,
            model: actualUsedModel,
            created_at: new Date().toISOString(),
          },
        ])
      }
      setStreamText('')
      void refreshConversations()
    } catch (err) {
      if ((err as Error).name !== 'AbortError') {
        if (err instanceof ApiError && err.code === CODE_GUEST_QUOTA_EXCEEDED) {
          setMessages((prev) => prev.filter((m) => m.id !== userTempMsg.id))
          if (!overrideText) setInput(content)
          setPendingImages(savedPendingImages)
          void onRefreshGuestQuota()
          onRequireLogin(err.message)
          return
        }
        if (err instanceof ApiError && err.code === 40100) {
          setMessages((prev) => prev.filter((m) => m.id !== userTempMsg.id))
          onRequireLogin('登录状态已失效，请重新登录')
          return
        }
        // 如果被前置拦截器拦下，撤回刚插入的乐观用户消息
        if (err instanceof ApiError && (err.code === 40001 || err.code === 40002)) {
          setMessages((prev) => prev.filter((m) => m.id !== userTempMsg.id))
        }
        setErrorMsg(err instanceof Error ? err.message : '对话请求失败')
      }
    } finally {
      setStreaming(false)
      abortRef.current = null
      if (isGuest) {
        void onRefreshGuestQuota()
      }
    }
  }

  const renderConversationList = (closeDrawerOnSelect: boolean) => {
    const reachedLimit = conversations.length >= effectiveMaxConvs
    return (
      <>
        <button
          type="button"
          onClick={handleNewConversation}
          className={`mb-2 flex w-full items-center justify-center gap-2 rounded-xl border px-3 py-2.5 text-sm font-semibold transition ${
            reachedLimit
              ? 'border-amber-400/45 bg-amber-500/12 text-amber-200 hover:bg-amber-500/20'
              : 'border-[#0ac8b9]/50 bg-[#0ac8b9]/15 text-[#5eead4] hover:bg-[#0ac8b9]/25'
          }`}
        >
          <Plus className="h-4 w-4" />
          新建实战会话
        </button>

        <div className="mb-2.5 flex items-center justify-between px-1 text-[11px]">
          <span className={reachedLimit ? 'font-medium text-amber-300' : 'text-slate-400'}>
            会话 {conversations.length} / {effectiveMaxConvs}
          </span>
          {isGuest ? (
            <button
              type="button"
              onClick={() =>
                onRequireLogin('登录账号可解锁至 30 个云端会话，并解除单功能 3 次体验限制')
              }
              className="text-[#e6c989] hover:underline"
            >
              登录扩至 30
            </button>
          ) : (
            reachedLimit && <span className="text-amber-300/90">删除旧会话可释放</span>
          )}
        </div>

        <div className="min-h-0 flex-1 space-y-1 overflow-y-auto pr-1">
          {loadingList && conversations.length === 0 ? (
            <div className="flex items-center justify-center py-8 text-xs text-slate-500">
              <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" />
              加载会话...
            </div>
          ) : conversations.length === 0 ? (
            <div className="px-2 py-8 text-center text-xs leading-relaxed text-slate-500">
              {isGuest ? (
                <div className="space-y-2.5">
                  <p>游客最多可创建 {effectiveMaxConvs} 个实战会话，直接提问即可自动创建。</p>
                  <button
                    type="button"
                    onClick={() =>
                      onRequireLogin('登录后可创建最多 30 个云端会话，并解除体验次数限制')
                    }
                    className="rounded-lg border border-[#c8aa6e]/40 bg-[#c8aa6e]/12 px-3 py-1.5 text-[11px] font-semibold text-[#f0d89d] hover:bg-[#c8aa6e]/20"
                  >
                    登录解锁 30 个会话
                  </button>
                </div>
              ) : (
                '还没有历史会话，直接提问即可自动创建'
              )}
            </div>
          ) : (
            conversations.map((conv) => {
              const active = conv.id === activeConvId
              const champ = catalog.findChampion(conv.champion)
              return (
                <div
                  key={conv.id}
                  onClick={() => {
                    onSelectConv(conv.id)
                    if (closeDrawerOnSelect) setDrawerOpen(false)
                  }}
                  className={`group flex cursor-pointer items-center gap-2 rounded-xl border px-2.5 py-2.5 text-sm transition lg:py-2 ${
                    active
                      ? 'border-[#0ac8b9]/50 bg-[#0f2238] text-[#f0e6d2]'
                      : 'border-transparent text-slate-300 hover:border-white/10 hover:bg-white/5'
                  }`}
                >
                  {champ ? (
                    <ChampionAvatar champion={champ} size="xs" />
                  ) : (
                    <MessageSquare className="h-4 w-4 shrink-0 text-[#c8aa6e]/70" />
                  )}

                  {editingId === conv.id ? (
                    <div
                      className="flex flex-1 items-center gap-1"
                      onClick={(e) => e.stopPropagation()}
                    >
                      <input
                        value={editingTitle}
                        onChange={(e) => setEditingTitle(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') void handleRenameSubmit(conv.id)
                          if (e.key === 'Escape') setEditingId('')
                        }}
                        autoFocus
                        className="w-full rounded bg-slate-900 px-1.5 py-0.5 text-xs text-white outline-none ring-1 ring-[#0ac8b9]"
                      />
                      <button
                        type="button"
                        onClick={() => void handleRenameSubmit(conv.id)}
                        className="text-emerald-400 hover:text-emerald-300"
                      >
                        <Check className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  ) : (
                    <>
                      <span className="min-w-0 flex-1 truncate text-xs font-medium">
                        {conv.title || '新对话'}
                      </span>
                      <div className="flex shrink-0 items-center gap-0.5">
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation()
                            setEditingId(conv.id)
                            setEditingTitle(conv.title)
                          }}
                          className="rounded p-1 text-slate-500 transition hover:bg-white/10 hover:text-[#f0e6d2] lg:opacity-0 lg:group-hover:opacity-100"
                          title="重命名"
                        >
                          <Pencil className="h-3 w-3" />
                        </button>
                        <button
                          type="button"
                          onClick={(e) => void handleDeleteConv(conv.id, e)}
                          className="rounded p-1 text-slate-400 transition hover:bg-rose-500/20 hover:text-rose-300"
                          title="删除会话"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </>
                  )}
                </div>
              )
            })
          )}
        </div>
      </>
    )
  }

  return (
    <div className="flex h-full min-h-0 gap-3 lg:gap-4">
      {/* 桌面端左侧历史会话栏 */}
      <aside className="hidden w-64 shrink-0 flex-col rounded-2xl border border-[#c8aa6e]/20 bg-[#091222]/90 p-3 lg:flex">
        {renderConversationList(false)}
      </aside>

      {/* 手机/平板端历史会话抽屉 */}
      {drawerOpen && (
        <div
          onClick={() => setDrawerOpen(false)}
          className="fixed inset-0 z-50 flex bg-black/70 backdrop-blur-xs lg:hidden"
        >
          <aside
            onClick={(e) => e.stopPropagation()}
            className="safe-top safe-bottom flex h-full w-[min(82vw,300px)] flex-col border-r border-[#c8aa6e]/25 bg-[#081120] p-3 shadow-2xl"
          >
            <div className="mb-3 flex items-center justify-between px-1">
              <span className="flex items-center gap-1.5 text-sm font-bold text-[#f0e6d2]">
                <History className="h-4 w-4 text-[#0ac8b9]" />
                历史会话（{conversations.length}/{effectiveMaxConvs}）
              </span>
              <button
                type="button"
                onClick={() => setDrawerOpen(false)}
                className="rounded-lg p-1.5 text-slate-400 hover:bg-white/10 hover:text-white"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            {renderConversationList(true)}
          </aside>
        </div>
      )}

      {/* 主聊天区 */}
      <section className="flex min-w-0 flex-1 flex-col rounded-2xl border border-[#c8aa6e]/20 bg-[#091222]/85">
        {/* 手机/平板端顶部会话工具栏（打开历史抽屉 + 快速新建会话） */}
        <div className="flex shrink-0 items-center justify-between gap-2 border-b border-[#c8aa6e]/15 px-3 py-2 lg:hidden">
          <button
            type="button"
            onClick={() => setDrawerOpen(true)}
            className="inline-flex items-center gap-1.5 rounded-lg border border-white/10 bg-[#0d192c] px-2.5 py-1.5 text-xs font-medium text-slate-200 active:bg-white/10"
          >
            <History className="h-3.5 w-3.5 text-[#0ac8b9]" />
            <span>会话</span>
            <span className="rounded bg-[#0ac8b9]/20 px-1 text-[10px] text-[#5eead4]">
              {conversations.length}/{effectiveMaxConvs}
            </span>
          </button>
          <span className="min-w-0 flex-1 truncate text-center text-xs font-medium text-slate-300">
            {activeConv?.title || '新实战对话'}
          </span>
          <div className="flex shrink-0 items-center gap-1.5">
            {activeConv && (
              <button
                type="button"
                onClick={() => void handleDeleteConv(activeConv.id)}
                title="删除当前会话"
                className="inline-flex h-7 w-7 items-center justify-center rounded-lg border border-white/10 bg-[#0d192c] text-slate-400 active:bg-rose-500/20 active:text-rose-300"
              >
                <Trash2 className="h-3.5 w-3.5" />
              </button>
            )}
            <button
              type="button"
              onClick={handleNewConversation}
              className="inline-flex items-center gap-1 rounded-lg border border-[#0ac8b9]/40 bg-[#0ac8b9]/15 px-2.5 py-1.5 text-xs font-semibold text-[#5eead4] active:bg-[#0ac8b9]/25"
            >
              <Plus className="h-3.5 w-3.5" />
              <span>新对话</span>
            </button>
          </div>
        </div>

        {/* 消息列表 */}
        <div className="min-h-0 flex-1 space-y-4 overflow-y-auto px-3 py-3.5 sm:space-y-5 sm:px-5 sm:py-5">
          {loadingMsgs ? (
            <div className="flex h-full items-center justify-center text-sm text-slate-400">
              <Loader2 className="mr-2 h-4 w-4 animate-spin text-[#0ac8b9]" />
              正在加载历史记录...
            </div>
          ) : messages.length === 0 && !streaming ? (
            <div className="mx-auto flex h-full max-w-2xl flex-col items-center justify-center px-1 text-center">
              <div className="mb-3 flex h-12 w-12 items-center justify-center rounded-2xl border border-[#c8aa6e]/40 bg-gradient-to-br from-[#0ac8b9]/20 to-[#c8aa6e]/15 shadow-lg sm:mb-4 sm:h-14 sm:w-14">
                <Sparkles className="h-6 w-6 text-[#0ac8b9] sm:h-7 sm:w-7" />
              </div>
              <h2 className="text-lg font-bold tracking-wide text-[#f0e6d2] sm:text-xl">
                {season.chat_title || `海克斯大乱斗 ${season.version} 实战对话助手`}
              </h2>
              <p className="mt-1.5 text-xs text-slate-400 sm:mt-2 sm:text-sm">
                联动实时版本榜单与图文徽章渲染 · 支持相册选图或{' '}
                <kbd className="hidden rounded border border-white/15 bg-white/5 px-1.5 py-0.5 text-xs text-[#c8aa6e] sm:inline">
                  Ctrl+V
                </kbd>
                <span className="sm:hidden">直接上传</span> 截图解析
              </p>
              <div className="mt-4 grid w-full gap-2 sm:mt-6 sm:grid-cols-2 sm:gap-2.5">
                {(season.quick_prompts && season.quick_prompts.length > 0
                  ? season.quick_prompts
                  : FALLBACK_QUICK_PROMPTS
                ).map((q) => (
                  <button
                    key={q}
                    type="button"
                    onClick={() => void handleSend(q)}
                    className="rounded-xl border border-[#c8aa6e]/20 bg-[#0d192c] p-3 text-left text-xs leading-relaxed text-slate-200 transition hover:border-[#0ac8b9]/50 hover:bg-[#11223a] active:bg-[#142945] sm:p-3.5"
                  >
                    {q}
                  </button>
                ))}
              </div>
            </div>
          ) : (
            <>
              {messages.map((msg) => {
                const displayModel = formatModelLabel(msg.model, modelCatalog)
                return (
                  <div
                    key={msg.id}
                    className={`flex ${msg.role === 'user' ? 'justify-end' : 'justify-start'}`}
                  >
                    {msg.role === 'user' ? (
                      <div className="max-w-[88%] space-y-2 rounded-2xl rounded-tr-sm border border-[#0ac8b9]/35 bg-[#0e263b] px-3.5 py-2.5 text-sm text-[#f0e6d2] shadow-md sm:max-w-[82%] sm:px-4 sm:py-3">
                        {msg.attachments && msg.attachments.length > 0 && (
                          <div className="flex flex-wrap gap-2">
                            {msg.attachments.map((att) => (
                              <AuthImage key={att.id} fileId={att.id} alt={att.file_name} />
                            ))}
                          </div>
                        )}
                        <div className="whitespace-pre-wrap break-words leading-relaxed">
                          {msg.content}
                        </div>
                      </div>
                    ) : (
                      <div className="w-full max-w-[97%] sm:max-w-[92%]">
                        {isChampionGuide(msg.structured_data) ? (
                          <ChampionGuideCard guide={msg.structured_data} catalog={catalog} />
                        ) : isAugmentPick(msg.structured_data) ? (
                          <AugmentPickCard result={msg.structured_data} catalog={catalog} />
                        ) : (
                          <div className="rounded-2xl rounded-tl-sm border border-[#c8aa6e]/20 bg-[#0d1729]/95 px-3.5 py-3 shadow-md sm:px-5 sm:py-4">
                            <RichMarkdown content={msg.content} catalog={catalog} />
                            {displayModel && (
                              <div className="mt-2.5 flex items-center justify-end gap-1.5 border-t border-white/5 pt-1.5 text-[10px] text-slate-500">
                                <Cpu className="h-3 w-3 text-[#c8aa6e]/70" />
                                <span>{displayModel}</span>
                              </div>
                            )}
                          </div>
                        )}
                      </div>
                    )}
                  </div>
                )
              })}

              {streaming && (
                <div className="flex justify-start">
                  <div className="w-full max-w-[97%] rounded-2xl rounded-tl-sm border border-[#0ac8b9]/35 bg-[#0d1729]/95 px-3.5 py-3 shadow-md sm:max-w-[92%] sm:px-5 sm:py-4">
                    {streamText ? (
                      <RichMarkdown content={streamText} catalog={catalog} />
                    ) : (
                      <div className="flex items-center gap-2 text-xs text-[#5eead4]">
                        <Loader2 className="h-4 w-4 animate-spin" />
                        <span>正在检索实时版本数据与知识库，生成海克斯攻略...</span>
                      </div>
                    )}
                  </div>
                </div>
              )}
              <div ref={bottomRef} />
            </>
          )}
        </div>

        {/* 错误提示条 */}
        {errorMsg && (
          <div className="mx-3 mb-2 flex items-center justify-between gap-2 rounded-xl border border-rose-500/40 bg-rose-950/40 px-3 py-2 text-xs text-rose-200 sm:mx-5 sm:px-3.5">
            <span className="flex items-center gap-2">
              <AlertCircle className="h-4 w-4 shrink-0 text-rose-400" />
              {errorMsg}
            </span>
            <button type="button" onClick={() => setErrorMsg('')} className="text-rose-300">
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        )}

        {/* 底部输入栏（模型下拉选择器 + 粘贴/选图上传） */}
        <div className="border-t border-[#c8aa6e]/20 p-2.5 sm:p-4">
          {/* 模型下拉控制条（仅展示 Chase-Spark / Chase-Nova，彻底不暴露底层厂商与模型名称） */}
          <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
            <div ref={modelDropdownRef} className="relative" onWheel={handleModelWheel}>
              <button
                type="button"
                disabled={streaming}
                onClick={() => setModelMenuOpen((v) => !v)}
                title="点击下拉选择模型（桌面端支持滚轮切换）"
                className="inline-flex items-center gap-2 rounded-xl border border-[#c8aa6e]/30 bg-[#081223] px-3 py-1.5 text-xs font-semibold text-[#f0e6d2] transition hover:border-[#0ac8b9]/55 disabled:opacity-50"
              >
                <Cpu className="h-3.5 w-3.5 text-[#0ac8b9]" />
                <span>{activeModelOption?.label || formatModelLabel(selectedModel, modelCatalog)}</span>
                {activeModelOption?.supports_vision && (
                  <Eye className="h-3 w-3 text-amber-300/80" />
                )}
                <ChevronDown
                  className={`h-3.5 w-3.5 text-slate-400 transition-transform ${
                    modelMenuOpen ? 'rotate-180' : ''
                  }`}
                />
              </button>

              {modelMenuOpen && (
                <div className="absolute bottom-full left-0 z-40 mb-2 w-60 overflow-hidden rounded-xl border border-[#c8aa6e]/35 bg-[#081224]/98 p-1.5 shadow-2xl backdrop-blur-md">
                  <div className="px-2.5 py-1 text-[10px] font-medium text-slate-400">
                    选择对话引擎
                  </div>
                  {modelCatalog.models.map((m) => {
                    const active = m.id === selectedModel
                    return (
                      <button
                        key={m.id}
                        type="button"
                        onClick={() => handleSelectModel(m.id)}
                        className={`flex w-full items-start justify-between gap-2 rounded-lg px-2.5 py-2 text-left transition ${
                          active
                            ? 'bg-[#0ac8b9]/18 text-[#5eead4]'
                            : 'text-slate-200 hover:bg-white/5'
                        }`}
                      >
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-1.5 text-xs font-semibold">
                            <span>{m.label}</span>
                            {m.supports_vision && (
                              <span className="inline-flex items-center gap-0.5 rounded bg-amber-400/15 px-1 py-0.5 text-[9px] font-medium text-amber-200">
                                <Eye className="h-2.5 w-2.5" />
                                识图
                              </span>
                            )}
                          </div>
                          {m.description && (
                            <div className="mt-0.5 text-[11px] leading-snug text-slate-400">
                              {m.description}
                            </div>
                          )}
                        </div>
                        {active && <Check className="mt-0.5 h-4 w-4 shrink-0 text-[#0ac8b9]" />}
                      </button>
                    )
                  })}
                </div>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-2">
              {guestQuota?.is_guest && (
                <button
                  type="button"
                  onClick={() =>
                    onRequireLogin('登录或注册召唤师账号，即可解除游客体验次数限制并保存历史对话')
                  }
                  className={`inline-flex items-center gap-1 rounded-lg border px-2.5 py-1 text-[11px] font-medium transition ${
                    guestQuota.chat.remaining <= 0
                      ? 'border-amber-400/50 bg-amber-500/15 text-amber-200 hover:bg-amber-500/25'
                      : 'border-[#c8aa6e]/30 bg-[#c8aa6e]/10 text-[#e6c989] hover:border-[#c8aa6e]/55'
                  }`}
                >
                  {guestQuota.chat.remaining <= 0
                    ? '游客体验已达上限 · 登录解除限制'
                    : `游客剩余 ${guestQuota.chat.remaining}/${guestQuota.chat.limit} 次`}
                </button>
              )}

              {pendingImages.length > 0 && activeModelOption && !activeModelOption.supports_vision ? (
                <span className="inline-flex items-center gap-1 rounded-lg border border-amber-400/35 bg-amber-500/10 px-2.5 py-1 text-[11px] text-amber-200">
                  <Eye className="h-3 w-3" />
                  当前含截图，本轮自动切换 {formatModelLabel(modelCatalog.vision_model, modelCatalog)} 识图
                </span>
              ) : (
                activeModelOption?.description && (
                  <span className="hidden text-[11px] text-slate-500 sm:inline">
                    {activeModelOption.description}
                  </span>
                )
              )}
            </div>
          </div>

          {pendingImages.length > 0 && (
            <div className="mb-2.5 flex flex-wrap gap-2">
              {pendingImages.map((img) => (
                <div key={img.id} className="relative">
                  <img
                    src={img.previewUrl}
                    alt={img.fileName}
                    className="h-14 w-20 rounded-lg border border-[#0ac8b9]/50 object-cover sm:h-16 sm:w-24"
                  />
                  {img.sizeLabel && (
                    <span className="absolute bottom-1 left-1 rounded bg-black/75 px-1 py-0.5 text-[9px] text-slate-200">
                      {img.sizeLabel}
                    </span>
                  )}
                  <button
                    type="button"
                    onClick={() =>
                      setPendingImages((prev) => prev.filter((item) => item.id !== img.id))
                    }
                    className="absolute -right-1.5 -top-1.5 rounded-full bg-slate-900 p-0.5 text-slate-200 ring-1 ring-white/20 hover:bg-rose-600"
                  >
                    <X className="h-3 w-3" />
                  </button>
                </div>
              ))}
            </div>
          )}

          <div
            onDragOver={(e) => e.preventDefault()}
            onDrop={(e) => {
              e.preventDefault()
              void uploadFiles(Array.from(e.dataTransfer.files))
            }}
            className="flex items-end gap-2 rounded-2xl border border-[#c8aa6e]/25 bg-[#0c1628] p-2 focus-within:border-[#0ac8b9]/60 sm:gap-2.5 sm:p-2.5"
          >
            <input
              ref={fileInputRef}
              type="file"
              accept="image/*"
              multiple
              className="hidden"
              onChange={(e) => {
                if (e.target.files) void uploadFiles(Array.from(e.target.files))
                e.target.value = ''
              }}
            />
            <button
              type="button"
              onClick={() => fileInputRef.current?.click()}
              disabled={uploadingImg || streaming}
              title="上传或粘贴游戏截图"
              className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border border-white/10 bg-[#122038] text-slate-300 transition hover:border-[#0ac8b9]/50 hover:text-[#5eead4] disabled:opacity-50"
            >
              {uploadingImg ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <ImagePlus className="h-4 w-4" />
              )}
            </button>

            <textarea
              value={input}
              onChange={(e) => setInput(e.target.value)}
              onPaste={handlePaste}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault()
                  void handleSend()
                }
              }}
              rows={1}
              placeholder="输入问题，或上传游戏截图..."
              className="max-h-32 min-h-[40px] flex-1 resize-none bg-transparent py-2 text-sm leading-6 text-[#f0e6d2] placeholder:truncate placeholder:text-xs placeholder:text-slate-500 sm:placeholder:text-sm outline-none"
            />

            {streaming ? (
              <button
                type="button"
                onClick={() => abortRef.current?.abort()}
                className="flex h-10 shrink-0 items-center gap-1.5 rounded-xl border border-rose-400/50 bg-rose-500/20 px-3 text-xs font-semibold text-rose-200 hover:bg-rose-500/30 sm:px-4"
              >
                <Square className="h-3.5 w-3.5 fill-current" />
                <span>停止</span>
              </button>
            ) : (
              <button
                type="button"
                onClick={() => void handleSend()}
                disabled={(!input.trim() && pendingImages.length === 0) || uploadingImg}
                className="flex h-10 shrink-0 items-center gap-1.5 rounded-xl bg-gradient-to-r from-[#0ac8b9] to-[#0891b2] px-3.5 text-xs font-bold text-[#04101c] shadow transition hover:brightness-110 disabled:opacity-40 sm:px-4"
              >
                <Send className="h-3.5 w-3.5" />
                <span className="hidden xs:inline sm:inline">发送</span>
              </button>
            )}
          </div>
        </div>
      </section>
    </div>
  )
}
