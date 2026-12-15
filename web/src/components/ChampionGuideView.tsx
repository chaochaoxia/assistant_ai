import { useEffect, useRef, useState } from 'react'
import { AlertCircle, BookOpen, Loader2, Sparkles, Square } from 'lucide-react'
import { api } from '../lib/api'
import type { CatalogIndex } from '../lib/catalog'
import type { ChampionGuideOutput } from '../types/api'
import { ChampionGuideCard } from './ChampionGuideCard'
import { ChampionPicker } from './ChampionPicker'

const GUIDE_CACHE_KEY = 'hextech_last_champion_guide'

function loadCachedGuide(): {
  champion: string
  band: string
  enemyComp: string
  result: ChampionGuideOutput | null
} {
  try {
    const raw = sessionStorage.getItem(GUIDE_CACHE_KEY)
    if (raw) {
      const parsed = JSON.parse(raw)
      return {
        champion: typeof parsed.champion === 'string' ? parsed.champion : '',
        band: typeof parsed.band === 'string' ? parsed.band : '',
        enemyComp: typeof parsed.enemyComp === 'string' ? parsed.enemyComp : '',
        result: parsed.result ?? null,
      }
    }
  } catch {
    // 忽略存储读取异常
  }
  return { champion: '', band: '', enemyComp: '', result: null }
}

export function ChampionGuideView({ catalog }: { catalog: CatalogIndex }) {
  const cached = useRef(loadCachedGuide())
  const [champion, setChampion] = useState(cached.current.champion)
  const [band, setBand] = useState(cached.current.band)
  const [enemyComp, setEnemyComp] = useState(cached.current.enemyComp)
  const [loading, setLoading] = useState(false)
  const [progressChars, setProgressChars] = useState(0)
  const [result, setResult] = useState<ChampionGuideOutput | null>(cached.current.result)
  const [errorMsg, setErrorMsg] = useState('')

  useEffect(() => {
    try {
      sessionStorage.setItem(
        GUIDE_CACHE_KEY,
        JSON.stringify({ champion, band, enemyComp, result }),
      )
    } catch {
      // 忽略存储写入异常
    }
  }, [champion, band, enemyComp, result])

  const abortRef = useRef<AbortController | null>(null)

  const handleGenerate = async () => {
    const champ = champion.trim()
    if (!champ || loading) return

    setLoading(true)
    setErrorMsg('')
    setResult(null)
    setProgressChars(0)

    const controller = new AbortController()
    abortRef.current = controller

    try {
      await api.streamChampionGuide(
        {
          champion: champ,
          band: band.trim(),
          enemy_comp: enemyComp.trim(),
          stream: true,
        },
        {
          onDelta: (delta) => setProgressChars((n) => n + delta.length),
          onResult: (parsed) => setResult(parsed),
        },
        controller.signal,
      )
    } catch (err) {
      if ((err as Error).name !== 'AbortError') {
        setErrorMsg(err instanceof Error ? err.message : '生成英雄攻略失败')
      }
    } finally {
      setLoading(false)
      abortRef.current = null
    }
  }

  return (
    <div className="mx-auto flex h-full max-w-5xl flex-col gap-5 overflow-y-auto pb-8 pr-1">
      {/* 顶部查询表单 */}
      <div className="hex-card rounded-2xl p-5 shadow-lg">
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="flex items-center gap-2 text-lg font-bold text-[#f0e6d2]">
              <BookOpen className="h-5 w-5 text-[#0ac8b9]" />
              单英雄结构化攻略工作台
            </h2>
            <p className="mt-0.5 text-xs text-slate-400">
              聚焦「优先海克斯 · 核心联动 · 高胜率/整活出装」，首次查询自动同步最新 MCP 版本数据并沉淀本地 RAG
            </p>
          </div>
          {catalog.raw.patch && (
            <span className="rounded-lg border border-[#c8aa6e]/35 bg-[#c8aa6e]/10 px-2.5 py-1 text-xs font-semibold text-[#c8aa6e]">
              Patch {catalog.raw.patch}
            </span>
          )}
        </div>

        <div className="grid gap-3 md:grid-cols-2">
          <div>
            <label className="mb-1.5 block text-xs font-medium text-[#c8aa6e]">
              选择英雄 <span className="text-rose-400">*</span>
            </label>
            <ChampionPicker catalog={catalog} value={champion} onChange={setChampion} />
          </div>

          <div>
            <label className="mb-1.5 block text-xs font-medium text-[#c8aa6e]">
              敌方阵容特征（可选）
            </label>
            <input
              value={enemyComp}
              onChange={(e) => setEnemyComp(e.target.value)}
              placeholder="例如：3坦克高护甲 / 多刺客强开 / 强奶妈回血"
              className="w-full rounded-xl border border-[#c8aa6e]/30 bg-[#0b1527] px-3.5 py-2.5 text-sm text-[#f0e6d2] placeholder-slate-500 outline-none focus:border-[#0ac8b9]/65"
            />
          </div>
        </div>

        {/* 4.0 乐队快选 */}
        <div className="mt-3.5">
          <div className="mb-1.5 text-xs font-medium text-[#c8aa6e]">4.0 乐队机制（可选）</div>
          <div className="flex flex-wrap gap-1.5">
            {catalog.raw.bands.map((b) => {
              const active = band === b.name
              return (
                <button
                  key={b.name}
                  type="button"
                  title={b.desc}
                  onClick={() => setBand(active ? '' : b.name)}
                  className={`rounded-lg border px-2.5 py-1 text-xs font-medium transition ${
                    active
                      ? 'border-[#0ac8b9] bg-[#0ac8b9]/20 text-[#5eead4]'
                      : 'border-white/10 bg-[#0d192c] text-slate-300 hover:border-[#c8aa6e]/40'
                  }`}
                >
                  {b.name}
                </button>
              )
            })}
          </div>
        </div>

        <div className="mt-4 flex flex-wrap items-center justify-between gap-3 border-t border-white/5 pt-4">
          <div className="flex flex-wrap items-center gap-1.5 text-xs text-slate-400">
            <span>热门速查：</span>
            {['卡莎', '厄加特', '亚索', '卡牌', '大树', '赛娜'].map((name) => (
              <button
                key={name}
                type="button"
                onClick={() => setChampion(name)}
                className="rounded-md border border-white/10 bg-white/5 px-2 py-0.5 text-slate-300 transition hover:border-[#0ac8b9]/50 hover:text-white"
              >
                {name}
              </button>
            ))}
          </div>

          {loading ? (
            <button
              type="button"
              onClick={() => abortRef.current?.abort()}
              className="inline-flex items-center gap-2 rounded-xl border border-rose-400/50 bg-rose-500/20 px-5 py-2.5 text-xs font-semibold text-rose-200 hover:bg-rose-500/30"
            >
              <Square className="h-3.5 w-3.5 fill-current" />
              取消生成
            </button>
          ) : (
            <button
              type="button"
              disabled={!champion.trim()}
              onClick={() => void handleGenerate()}
              className="inline-flex items-center gap-2 rounded-xl bg-gradient-to-r from-[#c8aa6e] via-[#d9bd82] to-[#b8924f] px-5 py-2.5 text-xs font-bold text-[#08101c] shadow-lg transition hover:brightness-110 disabled:opacity-40"
            >
              <Sparkles className="h-4 w-4" />
              生成海克斯攻略卡片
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
        <div className="hex-card flex flex-col items-center justify-center rounded-2xl py-16 text-center">
          <Loader2 className="h-8 w-8 animate-spin text-[#0ac8b9]" />
          <div className="mt-3 text-sm font-semibold text-[#f0e6d2]">
            正在结合实时版本数据与 RAG 知识库构建「{champion}」攻略...
          </div>
          <div className="mt-1 text-xs text-slate-400">
            已接收结构化流数据 {progressChars} 字符，完成后自动渲染图文卡片
          </div>
        </div>
      )}

      {result && <ChampionGuideCard guide={result} catalog={catalog} />}
    </div>
  )
}
