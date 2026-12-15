import React, { useEffect, useRef, useState } from 'react'
import {
  AlertCircle,
  Check,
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
import { api, ApiError } from '../lib/api'
import type { CatalogIndex } from '../lib/catalog'
import { formatFileSize, prepareImageForUpload } from '../lib/imageUpload'
import type { AugmentPickOutput, ChampionGuideOutput, Conversation, Message } from '../types/api'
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

const QUICK_PROMPTS = [
  '当前最新版本 S 级胜率最高的前 5 名英雄是谁？',
  '卡莎拿到秘术冲拳后，海克斯联动和核心装备怎么出？',
  '厄加特拿到黄金海克斯「装甲冲击」怎么转纯护甲核弹流？',
  '海克斯大乱斗 4.0 有哪些已经移除的旧海克斯要注意避坑？',
]

function isChampionGuide(data: unknown): data is ChampionGuideOutput {
  return Boolean(data && typeof data === 'object' && 'priority_augments' in data)
}

function isAugmentPick(data: unknown): data is AugmentPickOutput {
  return Boolean(data && typeof data === 'object' && 'best_pick' in data)
}

export function ChatView({
  catalog,
  activeConvId,
  onSelectConv,
}: {
  catalog: CatalogIndex
  activeConvId: string
  onSelectConv: (id: string) => void
}) {
  const [conversations, setConversations] = useState<Conversation[]>([])
  const [messages, setMessages] = useState<Message[]>([])
  const [loadingList, setLoadingList] = useState(false)
  const [loadingMsgs, setLoadingMsgs] = useState(false)
  const [input, setInput] = useState('')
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

  const refreshConversations = async () => {
    setLoadingList(true)
    try {
      const res = await api.listConversations(40, 0)
      setConversations(res.items || [])
    } catch {
      // 忽略首次未登录错误，由上层登录弹窗处理
    } finally {
      setLoadingList(false)
    }
  }

  useEffect(() => {
    void refreshConversations()
  }, [])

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

  const handleNewConversation = async () => {
    try {
      const conv = await api.createConversation({ scene: 'chat' })
      setConversations((prev) => [conv, ...prev])
      onSelectConv(conv.id)
      setMessages([])
      setErrorMsg('')
    } catch (err) {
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

  const handleDeleteConv = async (id: string, e: React.MouseEvent) => {
    e.stopPropagation()
    try {
      await api.deleteConversation(id)
      setConversations((prev) => prev.filter((c) => c.id !== id))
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

    setErrorMsg('')
    let targetConvId = activeConvId
    try {
      if (!targetConvId) {
        const conv = await api.createConversation({ scene: 'chat' })
        targetConvId = conv.id
        setConversations((prev) => [conv, ...prev])
        onSelectConv(conv.id)
      }
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '创建会话失败')
      return
    }

    const imageIds = pendingImages.map((p) => p.id)
    const userTempMsg: Message = {
      id: `temp-u-${Date.now()}`,
      conversation_id: targetConvId,
      role: 'user',
      content: content || '请帮我解析这张游戏截图',
      attachments: pendingImages.map((p) => ({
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

    try {
      await api.streamChatMessage(
        targetConvId,
        { content, image_ids: imageIds, stream: true },
        {
          onDelta: (delta) => {
            accumulated += delta
            setStreamText(accumulated)
          },
          onDone: () => {
            // 流结束后统一从服务端拉取最新落库消息并刷新标题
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
            created_at: new Date().toISOString(),
          },
        ])
      }
      setStreamText('')
      void refreshConversations()
    } catch (err) {
      if ((err as Error).name !== 'AbortError') {
        // 如果被前置拦截器拦下，撤回刚插入的乐观用户消息
        if (err instanceof ApiError && (err.code === 40001 || err.code === 40002)) {
          setMessages((prev) => prev.filter((m) => m.id !== userTempMsg.id))
        }
        setErrorMsg(err instanceof Error ? err.message : '对话请求失败')
      }
    } finally {
      setStreaming(false)
      abortRef.current = null
    }
  }

  return (
    <div className="flex h-full min-h-0 gap-4">
      {/* 左侧历史会话栏 */}
      <aside className="hidden w-64 shrink-0 flex-col rounded-2xl border border-[#c8aa6e]/20 bg-[#091222]/90 p-3 lg:flex">
        <button
          type="button"
          onClick={handleNewConversation}
          className="mb-3 flex w-full items-center justify-center gap-2 rounded-xl border border-[#0ac8b9]/50 bg-[#0ac8b9]/15 px-3 py-2.5 text-sm font-semibold text-[#5eead4] transition hover:bg-[#0ac8b9]/25"
        >
          <Plus className="h-4 w-4" />
          新建实战会话
        </button>

        <div className="min-h-0 flex-1 space-y-1 overflow-y-auto pr-1">
          {loadingList && conversations.length === 0 ? (
            <div className="flex items-center justify-center py-8 text-xs text-slate-500">
              <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" />
              加载会话...
            </div>
          ) : conversations.length === 0 ? (
            <div className="px-2 py-8 text-center text-xs text-slate-500">
              还没有历史会话，直接提问即可自动创建
            </div>
          ) : (
            conversations.map((conv) => {
              const active = conv.id === activeConvId
              const champ = catalog.findChampion(conv.champion)
              return (
                <div
                  key={conv.id}
                  onClick={() => onSelectConv(conv.id)}
                  className={`group flex cursor-pointer items-center gap-2 rounded-xl border px-2.5 py-2 text-sm transition ${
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
                      <div className="hidden shrink-0 items-center gap-1 group-hover:flex">
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation()
                            setEditingId(conv.id)
                            setEditingTitle(conv.title)
                          }}
                          className="rounded p-1 text-slate-400 hover:bg-white/10 hover:text-[#f0e6d2]"
                          title="重命名"
                        >
                          <Pencil className="h-3 w-3" />
                        </button>
                        <button
                          type="button"
                          onClick={(e) => void handleDeleteConv(conv.id, e)}
                          className="rounded p-1 text-slate-400 hover:bg-rose-500/20 hover:text-rose-300"
                          title="删除"
                        >
                          <Trash2 className="h-3 w-3" />
                        </button>
                      </div>
                    </>
                  )}
                </div>
              )
            })
          )}
        </div>
      </aside>

      {/* 主聊天区 */}
      <section className="flex min-w-0 flex-1 flex-col rounded-2xl border border-[#c8aa6e]/20 bg-[#091222]/85">
        {/* 消息列表 */}
        <div className="min-h-0 flex-1 space-y-5 overflow-y-auto px-5 py-5">
          {loadingMsgs ? (
            <div className="flex h-full items-center justify-center text-sm text-slate-400">
              <Loader2 className="mr-2 h-4 w-4 animate-spin text-[#0ac8b9]" />
              正在加载历史记录...
            </div>
          ) : messages.length === 0 && !streaming ? (
            <div className="mx-auto flex h-full max-w-2xl flex-col items-center justify-center text-center">
              <div className="mb-4 flex h-14 w-14 items-center justify-center rounded-2xl border border-[#c8aa6e]/40 bg-gradient-to-br from-[#0ac8b9]/20 to-[#c8aa6e]/15 shadow-lg">
                <Sparkles className="h-7 w-7 text-[#0ac8b9]" />
              </div>
              <h2 className="text-xl font-bold tracking-wide text-[#f0e6d2]">
                海克斯大乱斗 4.0 实战对话助手
              </h2>
              <p className="mt-2 text-sm text-slate-400">
                自动联动实时版本榜单、混合 RAG 知识库与图文徽章渲染 · 支持{' '}
                <kbd className="rounded border border-white/15 bg-white/5 px-1.5 py-0.5 text-xs text-[#c8aa6e]">
                  Ctrl+V
                </kbd>{' '}
                直接粘贴游戏截图解析
              </p>
              <div className="mt-6 grid w-full gap-2.5 sm:grid-cols-2">
                {QUICK_PROMPTS.map((q) => (
                  <button
                    key={q}
                    type="button"
                    onClick={() => void handleSend(q)}
                    className="rounded-xl border border-[#c8aa6e]/20 bg-[#0d192c] p-3.5 text-left text-xs leading-relaxed text-slate-200 transition hover:border-[#0ac8b9]/50 hover:bg-[#11223a]"
                  >
                    {q}
                  </button>
                ))}
              </div>
            </div>
          ) : (
            <>
              {messages.map((msg) => (
                <div
                  key={msg.id}
                  className={`flex ${msg.role === 'user' ? 'justify-end' : 'justify-start'}`}
                >
                  {msg.role === 'user' ? (
                    <div className="max-w-[82%] space-y-2 rounded-2xl rounded-tr-sm border border-[#0ac8b9]/35 bg-[#0e263b] px-4 py-3 text-sm text-[#f0e6d2] shadow-md">
                      {msg.attachments && msg.attachments.length > 0 && (
                        <div className="flex flex-wrap gap-2">
                          {msg.attachments.map((att) => (
                            <AuthImage key={att.id} fileId={att.id} alt={att.file_name} />
                          ))}
                        </div>
                      )}
                      <div className="whitespace-pre-wrap leading-relaxed">{msg.content}</div>
                    </div>
                  ) : (
                    <div className="w-full max-w-[92%]">
                      {isChampionGuide(msg.structured_data) ? (
                        <ChampionGuideCard guide={msg.structured_data} catalog={catalog} />
                      ) : isAugmentPick(msg.structured_data) ? (
                        <AugmentPickCard result={msg.structured_data} catalog={catalog} />
                      ) : (
                        <div className="rounded-2xl rounded-tl-sm border border-[#c8aa6e]/20 bg-[#0d1729]/95 px-5 py-4 shadow-md">
                          <RichMarkdown content={msg.content} catalog={catalog} />
                        </div>
                      )}
                    </div>
                  )}
                </div>
              ))}

              {streaming && (
                <div className="flex justify-start">
                  <div className="w-full max-w-[92%] rounded-2xl rounded-tl-sm border border-[#0ac8b9]/35 bg-[#0d1729]/95 px-5 py-4 shadow-md">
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
          <div className="mx-5 mb-2 flex items-center justify-between gap-2 rounded-xl border border-rose-500/40 bg-rose-950/40 px-3.5 py-2 text-xs text-rose-200">
            <span className="flex items-center gap-2">
              <AlertCircle className="h-4 w-4 shrink-0 text-rose-400" />
              {errorMsg}
            </span>
            <button type="button" onClick={() => setErrorMsg('')} className="text-rose-300">
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        )}

        {/* 底部输入栏（支持粘贴截图 / 选图上传） */}
        <div className="border-t border-[#c8aa6e]/20 p-4">
          {pendingImages.length > 0 && (
            <div className="mb-3 flex flex-wrap gap-2">
              {pendingImages.map((img) => (
                <div key={img.id} className="relative">
                  <img
                    src={img.previewUrl}
                    alt={img.fileName}
                    className="h-16 w-24 rounded-lg border border-[#0ac8b9]/50 object-cover"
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
            className="flex items-end gap-2.5 rounded-2xl border border-[#c8aa6e]/25 bg-[#0c1628] p-2.5 focus-within:border-[#0ac8b9]/60"
          >
            <input
              ref={fileInputRef}
              type="file"
              accept="image/png,image/jpeg,image/webp"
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
              title="上传或直接 Ctrl+V 粘贴游戏截图"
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
              placeholder="输入海克斯大乱斗 4.0 问题，或 Ctrl+V 直接粘贴选卡/战绩截图..."
              className="max-h-36 min-h-[40px] flex-1 resize-none bg-transparent py-2 text-sm text-[#f0e6d2] placeholder-slate-500 outline-none"
            />

            {streaming ? (
              <button
                type="button"
                onClick={() => abortRef.current?.abort()}
                className="flex h-10 shrink-0 items-center gap-1.5 rounded-xl border border-rose-400/50 bg-rose-500/20 px-4 text-xs font-semibold text-rose-200 hover:bg-rose-500/30"
              >
                <Square className="h-3.5 w-3.5 fill-current" />
                停止
              </button>
            ) : (
              <button
                type="button"
                onClick={() => void handleSend()}
                disabled={(!input.trim() && pendingImages.length === 0) || uploadingImg}
                className="flex h-10 shrink-0 items-center gap-1.5 rounded-xl bg-gradient-to-r from-[#0ac8b9] to-[#0891b2] px-4 text-xs font-bold text-[#04101c] shadow transition hover:brightness-110 disabled:opacity-40"
              >
                <Send className="h-3.5 w-3.5" />
                发送
              </button>
            )}
          </div>
        </div>
      </section>
    </div>
  )
}
