import { CheckCircle2, Flame, RefreshCw, ShieldAlert, Sparkles } from 'lucide-react'
import type { CatalogIndex } from '../lib/catalog'
import type { AugmentPickOutput } from '../types/api'
import { AugmentIcon, ChampionAvatar, ItemIcon } from './EntityBadge'

export function AugmentPickCard({
  result,
  catalog,
}: {
  result: AugmentPickOutput
  catalog: CatalogIndex
}) {
  const champAsset = catalog.findChampion(result.champion_name)
  const bestAugAsset = catalog.findAugment(result.best_pick)

  return (
    <div className="hex-card space-y-4 rounded-2xl p-3.5 shadow-xl sm:p-5">
      {/* 顶部极速决策横幅 */}
      <div
        className={`flex flex-wrap items-center justify-between gap-3 rounded-xl border p-3.5 sm:gap-4 sm:p-4 ${
          result.should_reroll
            ? 'border-amber-400/45 bg-amber-950/30'
            : 'border-[#0ac8b9]/50 bg-gradient-to-r from-[#0a2334]/95 to-[#0c1a2e]/95'
        }`}
      >
        <div className="flex min-w-0 items-center gap-3 sm:gap-3.5">
          <AugmentIcon augment={bestAugAsset} rarityOverride={result.tier} size="lg" />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-1.5 sm:gap-2">
              <span className="inline-flex items-center gap-1 rounded bg-[#0ac8b9]/20 px-2 py-0.5 text-[11px] font-bold text-[#5eead4]">
                <CheckCircle2 className="h-3.5 w-3.5" />
                首选锁卡
              </span>
              <h3 className="text-lg font-bold text-[#f0e6d2] sm:text-xl">{result.best_pick}</h3>
              {result.tier && (
                <span className="rounded border border-[#c8aa6e]/40 px-1.5 py-0.5 text-[11px] text-[#c8aa6e]">
                  {result.tier}
                </span>
              )}
            </div>
            <p className="mt-1 text-sm text-slate-200">{result.one_line_verdict}</p>
          </div>
        </div>

        <div className="flex items-center gap-3">
          {result.champion_name && (
            <div className="flex items-center gap-2 rounded-lg border border-white/10 bg-[#081223] px-2.5 py-1.5">
              <ChampionAvatar champion={champAsset} fallbackName={result.champion_name} size="sm" />
              <span className="text-xs font-medium text-[#f0e6d2]">{result.champion_name}</span>
            </div>
          )}
          <div
            className={`inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-semibold ${
              result.should_reroll
                ? 'border-amber-400/60 bg-amber-500/20 text-amber-200'
                : 'border-emerald-400/40 bg-emerald-500/15 text-emerald-200'
            }`}
          >
            <RefreshCw className="h-3.5 w-3.5" />
            {result.should_reroll ? '建议刷新 (Reroll)' : '无需刷新，直接拿'}
          </div>
        </div>
      </div>

      {result.should_reroll && result.reroll_reason && (
        <div className="rounded-xl border border-amber-400/30 bg-amber-950/20 px-3.5 py-2.5 text-xs text-amber-200">
          <span className="font-semibold">刷新原因：</span>
          {result.reroll_reason}
        </div>
      )}

      {/* 候选逐项评分对比 */}
      {result.options_analysis && result.options_analysis.length > 0 && (
        <div>
          <div className="mb-2.5 flex items-center gap-2 text-xs font-semibold text-[#c8aa6e]">
            <Sparkles className="h-3.5 w-3.5 text-[#0ac8b9]" />
            <span>多选一逐项分析</span>
            {result.ranking && result.ranking.length > 0 && (
              <span className="ml-auto font-normal text-slate-400">
                顺位：{result.ranking.join(' > ')}
              </span>
            )}
          </div>
          <div className="grid gap-3 md:grid-cols-3">
            {result.options_analysis.map((opt, idx) => {
              const isBest =
                opt.name === result.best_pick ||
                (result.ranking && result.ranking[0] === opt.name)
              const asset = catalog.findAugment(opt.name)
              const pct = Math.max(0, Math.min(100, (opt.score || 0) * 10))
              return (
                <div
                  key={`${opt.name}-${idx}`}
                  className={`rounded-xl border p-3.5 transition ${
                    isBest
                      ? 'hex-border-active bg-[#0c1f34]'
                      : 'border-white/10 bg-[#0a1426]/90'
                  }`}
                >
                  <div className="flex items-start gap-2.5">
                    <AugmentIcon augment={asset} rarityOverride={result.tier} size="md" />
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center justify-between gap-1">
                        <span className="truncate text-sm font-bold text-[#f0e6d2]">{opt.name}</span>
                        <span className="shrink-0 font-mono text-sm font-bold text-[#0ac8b9]">
                          {opt.score}/10
                        </span>
                      </div>
                      {opt.verdict && (
                        <span className="mt-0.5 inline-block rounded bg-white/10 px-1.5 py-0.5 text-[10px] text-[#c8aa6e]">
                          {opt.verdict}
                        </span>
                      )}
                    </div>
                  </div>
                  <div className="mt-2.5 h-1.5 w-full overflow-hidden rounded-full bg-slate-800">
                    <div
                      className={`h-full rounded-full ${
                        isBest
                          ? 'bg-gradient-to-r from-[#0ac8b9] to-amber-300'
                          : 'bg-slate-500'
                      }`}
                      style={{ width: `${pct}%` }}
                    />
                  </div>
                  <p className="mt-2 text-xs leading-relaxed text-slate-300">{opt.reason}</p>
                </div>
              )
            })}
          </div>
        </div>
      )}

      {/* 后续出装联动 + 整活转线提示 */}
      <div className="grid gap-3 md:grid-cols-2">
        {result.next_items && result.next_items.length > 0 && (
          <div className="rounded-xl border border-[#c8aa6e]/25 bg-[#091325] p-3.5">
            <div className="mb-2 text-xs font-semibold text-[#c8aa6e]">拿到后优先补装备</div>
            <div className="space-y-2">
              {result.next_items.map((ni, i) => (
                <div key={`${ni.item}-${i}`} className="flex items-start gap-2.5">
                  <ItemIcon item={catalog.findItem(ni.item)} fallbackName={ni.item} size="sm" />
                  <div className="text-xs">
                    <span className="font-semibold text-[#f0e6d2]">{ni.item}</span>
                    <p className="text-slate-400">{ni.reason}</p>
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}

        {result.fun_build_hint && (
          <div className="rounded-xl border border-fuchsia-400/25 bg-[#12122a]/80 p-3.5">
            <div className="mb-1.5 flex items-center gap-1.5 text-xs font-semibold text-fuchsia-300">
              <Flame className="h-3.5 w-3.5" />
              <span>{result.pivot_to_fun_build ? '可转整活流派！' : '整活联动提示'}</span>
            </div>
            <p className="text-xs leading-relaxed text-slate-300">{result.fun_build_hint}</p>
          </div>
        )}
      </div>

      {result.uncertain_notes && result.uncertain_notes.length > 0 && (
        <div className="flex items-start gap-2 rounded-lg border border-slate-700/60 bg-slate-900/60 px-3 py-2 text-xs text-slate-400">
          <ShieldAlert className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-400/80" />
          <div>{result.uncertain_notes.join('；')}</div>
        </div>
      )}
    </div>
  )
}
