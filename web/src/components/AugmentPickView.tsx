import React, { useMemo, useRef, useState } from 'react'
import {
  AlertCircle,
  ClipboardPaste,
  ImagePlus,
  Loader2,
  Search,
  Square,
  X,
  Zap,
} from 'lucide-react'
import { api } from '../lib/api'
import type { CatalogIndex } from '../lib/catalog'
import { formatFileSize, prepareImageForUpload } from '../lib/imageUpload'
import type { AugmentPickOutput } from '../types/api'
import { AugmentPickCard } from './AugmentPickCard'
import { ChampionPicker } from './ChampionPicker'
import { AugmentIcon } from './EntityBadge'

const TIER_OPTIONS = [
  { key: '棱彩', rarity: 'prismatic', cls: 'border-cyan-400/50 bg-cyan-500/15 text-cyan-200' },
  { key: '黄金', rarity: 'gold', cls: 'border-amber-400/50 bg-amber-500/15 text-amber-200' },
  { key: '白银', rarity: 'silver', cls: 'border-slate-400/50 bg-slate-500/20 text-slate-200' },
]

export function AugmentPickView({ catalog }: { catalog: CatalogIndex }) {
  const [champion, setChampion] = useState('')
  const [tier, setTier] = useState('黄金')
  const [selectedOptions, setSelectedOptions] = useState<string[]>([])
  const [augSearch, setAugSearch] = useState('')
  const [currentAugmentsText, setCurrentAugmentsText] = useState('')
  const [currentItemsText, setCurrentItemsText] = useState('')
  const [screenshot, setScreenshot] = useState<{
    id: string
    previewUrl: string
    fileName: string
    sizeNote: string
  } | null>(null)
  const [uploading, setUploading] = useState(false)
  const [loading, setLoading] = useState(false)
  const [progressChars, setProgressChars] = useState(0)
  const [result, setResult] = useState<AugmentPickOutput | null>(null)
  const [errorMsg, setErrorMsg] = useState('')

  const abortRef = useRef<AbortController | null>(null)
  const fileRef = useRef<HTMLInputElement | null>(null)

  const currentRarity = useMemo(() => {
    return TIER_OPTIONS.find((t) => t.key === tier)?.rarity || ''
  }, [tier])

  const filteredAugments = useMemo(() => {
    const q = augSearch.trim().toLowerCase()
    const pool = catalog.raw.augments.filter(
      (a) => !currentRarity || !q ? a.rarity === currentRarity || Boolean(q) : true,
    )
    if (!q) {
      return catalog.raw.augments.filter((a) => a.rarity === currentRarity).slice(0, 18)
    }
    return pool
      .filter(
        (a) =>
          a.name.toLowerCase().includes(q) ||
          a.en_name.toLowerCase().includes(q) ||
          a.description.toLowerCase().includes(q),
      )
      .slice(0, 18)
  }, [catalog, augSearch, currentRarity])

  const toggleOption = (name: string) => {
    setSelectedOptions((prev) => {
      if (prev.includes(name)) return prev.filter((x) => x !== name)
      if (prev.length >= 6) return prev
      return [...prev, name]
    })
  }

  const handleUploadFile = async (rawFile: File) => {
    setUploading(true)
    setErrorMsg('')
    try {
      const prepared = await prepareImageForUpload(rawFile)
      const att = await api.uploadImage(prepared.file)
      const sizeNote = prepared.compressed
        ? `已自动压缩 ${formatFileSize(prepared.originalSize)} → ${formatFileSize(prepared.finalSize)}`
        : `原图大小 ${formatFileSize(prepared.finalSize)}`
      setScreenshot({
        id: att.id,
        previewUrl: URL.createObjectURL(prepared.file),
        fileName: att.file_name,
        sizeNote,
      })
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '截图上传失败')
    } finally {
      setUploading(false)
    }
  }

  const handlePasteAnywhere = (e: React.ClipboardEvent) => {
    const items = Array.from(e.clipboardData.items)
    for (const item of items) {
      if (item.kind === 'file' && item.type.startsWith('image/')) {
        const file = item.getAsFile()
        if (file) {
          e.preventDefault()
          void handleUploadFile(file)
          break
        }
      }
    }
  }

  const splitList = (raw: string) =>
    raw
      .split(/[,，、/\s]+/)
      .map((s) => s.trim())
      .filter(Boolean)

  const canSubmit = Boolean(
    screenshot || (champion.trim() && tier && selectedOptions.length >= 2),
  )

  const handleDecide = async () => {
    if (!canSubmit || loading) return
    setLoading(true)
    setErrorMsg('')
    setResult(null)
    setProgressChars(0)

    const controller = new AbortController()
    abortRef.current = controller

    try {
      await api.streamAugmentPick(
        {
          champion: champion.trim(),
          tier: screenshot && selectedOptions.length === 0 ? '' : tier,
          options: selectedOptions,
          image_ids: screenshot ? [screenshot.id] : [],
          current_augments: splitList(currentAugmentsText),
          current_items: splitList(currentItemsText),
          stream: true,
        },
        {
          onDelta: (d) => setProgressChars((n) => n + d.length),
          onResult: (parsed) => setResult(parsed),
        },
        controller.signal,
      )
    } catch (err) {
      if ((err as Error).name !== 'AbortError') {
        setErrorMsg(err instanceof Error ? err.message : '海克斯三选一分析失败')
      }
    } finally {
      setLoading(false)
      abortRef.current = null
    }
  }

  return (
    <div
      onPaste={handlePasteAnywhere}
      className="mx-auto flex h-full max-w-5xl flex-col gap-5 overflow-y-auto pb-8 pr-1"
    >
      <div className="hex-card rounded-2xl p-5 shadow-lg">
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="flex items-center gap-2 text-lg font-bold text-[#f0e6d2]">
              <Zap className="h-5 w-5 text-amber-400" />
              局内海克斯三选一极速决策
            </h2>
            <p className="mt-0.5 text-xs text-slate-400">
              直接 <kbd className="rounded bg-white/10 px-1 py-0.5 text-[#c8aa6e]">Ctrl+V</kbd>{' '}
              粘贴局内选卡截图一键识别，或手动点选英雄与 3 个海克斯图标（自动联动当前版本组合库）
            </p>
          </div>
        </div>

        <div className="grid gap-4 lg:grid-cols-5">
          {/* 左侧：一键截图识别区 */}
          <div className="lg:col-span-2">
            <input
              ref={fileRef}
              type="file"
              accept="image/png,image/jpeg,image/webp"
              className="hidden"
              onChange={(e) => {
                const f = e.target.files?.[0]
                if (f) void handleUploadFile(f)
                e.target.value = ''
              }}
            />
            <div
              onDragOver={(e) => e.preventDefault()}
              onDrop={(e) => {
                e.preventDefault()
                const f = e.dataTransfer.files?.[0]
                if (f) void handleUploadFile(f)
              }}
              className="flex h-full min-h-[210px] flex-col items-center justify-center rounded-xl border border-dashed border-[#0ac8b9]/45 bg-[#081324] p-4 text-center transition hover:border-[#0ac8b9]"
            >
              {screenshot ? (
                <div className="relative w-full">
                  <img
                    src={screenshot.previewUrl}
                    alt={screenshot.fileName}
                    className="mx-auto max-h-48 rounded-lg border border-[#c8aa6e]/40 object-contain"
                  />
                  <button
                    type="button"
                    onClick={() => setScreenshot(null)}
                    className="absolute right-1 top-1 rounded-full bg-slate-900/90 p-1 text-slate-200 hover:bg-rose-600"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                  <div className="mt-2 text-xs text-[#5eead4]">
                    截图已就绪（{screenshot.sizeNote}），点击「AI 极速三选一决策」即可
                  </div>
                </div>
              ) : (
                <>
                  <div className="mb-2.5 flex h-11 w-11 items-center justify-center rounded-xl bg-[#0ac8b9]/15 text-[#0ac8b9]">
                    {uploading ? (
                      <Loader2 className="h-5 w-5 animate-spin" />
                    ) : (
                      <ClipboardPaste className="h-5 w-5" />
                    )}
                  </div>
                  <div className="text-sm font-semibold text-[#f0e6d2]">
                    粘贴 / 拖入海克斯选卡截图
                  </div>
                  <p className="mt-1 text-xs text-slate-400">
                    支持 PNG/JPG/WebP（单张 ≤ 5MB，大图自动无感压缩），纯截图无需填文字
                  </p>
                  <button
                    type="button"
                    onClick={() => fileRef.current?.click()}
                    disabled={uploading}
                    className="mt-3 inline-flex items-center gap-1.5 rounded-lg border border-[#c8aa6e]/40 bg-[#122038] px-3 py-1.5 text-xs font-medium text-[#f0e6d2] hover:border-[#0ac8b9]"
                  >
                    <ImagePlus className="h-3.5 w-3.5" />
                    选择本地图片
                  </button>
                </>
              )}
            </div>
          </div>

          {/* 右侧：手动文字/图标快选 */}
          <div className="space-y-3 lg:col-span-3">
            <div className="grid gap-3 sm:grid-cols-2">
              <div>
                <label className="mb-1 block text-xs font-medium text-[#c8aa6e]">
                  当前英雄 {screenshot ? '（截图可选填）' : '*'}
                </label>
                <ChampionPicker catalog={catalog} value={champion} onChange={setChampion} />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[#c8aa6e]">海克斯位阶</label>
                <div className="grid grid-cols-3 gap-1.5">
                  {TIER_OPTIONS.map((t) => (
                    <button
                      key={t.key}
                      type="button"
                      onClick={() => setTier(t.key)}
                      className={`rounded-xl border py-2 text-xs font-semibold transition ${
                        tier === t.key
                          ? t.cls
                          : 'border-white/10 bg-[#0b1527] text-slate-400 hover:border-white/25'
                      }`}
                    >
                      {t.key}
                    </button>
                  ))}
                </div>
              </div>
            </div>

            {/* 已选候选海克斯 */}
            <div>
              <div className="mb-1.5 flex items-center justify-between text-xs">
                <span className="font-medium text-[#c8aa6e]">
                  候选海克斯（点选 2~6 个，当前已选 {selectedOptions.length}）
                </span>
                {selectedOptions.length > 0 && (
                  <button
                    type="button"
                    onClick={() => setSelectedOptions([])}
                    className="text-slate-400 hover:text-rose-300"
                  >
                    清空
                  </button>
                )}
              </div>

              {selectedOptions.length > 0 && (
                <div className="mb-2 flex flex-wrap gap-1.5">
                  {selectedOptions.map((name) => (
                    <span
                      key={name}
                      className="inline-flex items-center gap-1.5 rounded-lg border border-[#0ac8b9]/50 bg-[#0d2236] px-2 py-1 text-xs font-medium text-[#f0e6d2]"
                    >
                      <AugmentIcon augment={catalog.findAugment(name)} rarityOverride={tier} size="xs" />
                      <span>{name}</span>
                      <button
                        type="button"
                        onClick={() => toggleOption(name)}
                        className="text-slate-400 hover:text-rose-300"
                      >
                        <X className="h-3 w-3" />
                      </button>
                    </span>
                  ))}
                </div>
              )}

              <div className="flex items-center gap-2 rounded-xl border border-white/10 bg-[#0b1527] px-3 py-1.5">
                <Search className="h-3.5 w-3.5 text-slate-400" />
                <input
                  value={augSearch}
                  onChange={(e) => setAugSearch(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && augSearch.trim()) {
                      e.preventDefault()
                      toggleOption(augSearch.trim())
                      setAugSearch('')
                    }
                  }}
                  placeholder="搜索海克斯名称（或直接回车添加自定义词条）..."
                  className="w-full bg-transparent text-xs text-[#f0e6d2] placeholder-slate-500 outline-none"
                />
              </div>

              <div className="mt-2 grid max-h-36 grid-cols-2 gap-1.5 overflow-y-auto pr-1 sm:grid-cols-3">
                {filteredAugments.map((aug) => {
                  const picked = selectedOptions.includes(aug.name)
                  return (
                    <button
                      key={aug.id}
                      type="button"
                      onClick={() => toggleOption(aug.name)}
                      title={aug.description}
                      className={`flex items-center gap-2 rounded-lg border px-2 py-1.5 text-left text-xs transition ${
                        picked
                          ? 'border-[#0ac8b9] bg-[#0e263b] text-[#f0e6d2]'
                          : 'border-white/5 bg-[#0d182b] text-slate-300 hover:border-[#c8aa6e]/40'
                      }`}
                    >
                      <AugmentIcon augment={aug} size="sm" />
                      <span className="truncate font-medium">{aug.name}</span>
                    </button>
                  )
                })}
              </div>
            </div>

            <div className="grid gap-2.5 sm:grid-cols-2">
              <input
                value={currentAugmentsText}
                onChange={(e) => setCurrentAugmentsText(e.target.value)}
                placeholder="已有海克斯（可选，空格/逗号分隔）"
                className="rounded-xl border border-white/10 bg-[#0b1527] px-3 py-2 text-xs text-[#f0e6d2] placeholder-slate-500 outline-none focus:border-[#0ac8b9]/50"
              />
              <input
                value={currentItemsText}
                onChange={(e) => setCurrentItemsText(e.target.value)}
                placeholder="已有装备（可选，如：心之钢 海妖杀手）"
                className="rounded-xl border border-white/10 bg-[#0b1527] px-3 py-2 text-xs text-[#f0e6d2] placeholder-slate-500 outline-none focus:border-[#0ac8b9]/50"
              />
            </div>
          </div>
        </div>

        <div className="mt-4 flex justify-end border-t border-white/5 pt-4">
          {loading ? (
            <button
              type="button"
              onClick={() => abortRef.current?.abort()}
              className="inline-flex items-center gap-2 rounded-xl border border-rose-400/50 bg-rose-500/20 px-5 py-2.5 text-xs font-semibold text-rose-200"
            >
              <Square className="h-3.5 w-3.5 fill-current" />
              取消分析
            </button>
          ) : (
            <button
              type="button"
              disabled={!canSubmit || uploading}
              onClick={() => void handleDecide()}
              className="inline-flex items-center gap-2 rounded-xl bg-gradient-to-r from-[#0ac8b9] to-[#0284c7] px-6 py-2.5 text-xs font-bold text-[#04101c] shadow-lg transition hover:brightness-110 disabled:opacity-40"
            >
              <Zap className="h-4 w-4" />
              AI 极速三选一决策
            </button>
          )}
        </div>
      </div>

      {errorMsg && (
        <div className="flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-950/40 px-4 py-3 text-xs text-rose-200">
          <AlertCircle className="h-4 w-4 shrink-0 text-rose-400" />
          <span>{errorMsg}</span>
        </div>
      )}

      {loading && !result && (
        <div className="hex-card flex flex-col items-center justify-center rounded-2xl py-14 text-center">
          <Loader2 className="h-8 w-8 animate-spin text-[#0ac8b9]" />
          <div className="mt-3 text-sm font-semibold text-[#f0e6d2]">
            {screenshot ? '正在识别截图并计算最优海克斯组合...' : '正在对比海克斯联动与胜率...'}
          </div>
          <div className="mt-1 text-xs text-slate-400">已接收 {progressChars} 字符</div>
        </div>
      )}

      {result && <AugmentPickCard result={result} catalog={catalog} />}
    </div>
  )
}
