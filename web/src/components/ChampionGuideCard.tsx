import { ArrowRight, Flame, ShieldAlert, Sparkles, Swords, Trophy } from 'lucide-react'
import type { CatalogIndex } from '../lib/catalog'
import type { ChampionGuideOutput, PriorityAugment } from '../types/api'
import { AugmentIcon, ChampionAvatar, ItemChip } from './EntityBadge'
import { HoverTooltip } from './HoverTooltip'

function PriorityBadge({ priority }: { priority: string }) {
  const p = (priority || '').toUpperCase()
  const cls =
    p.startsWith('S')
      ? 'border-amber-400/60 bg-amber-500/20 text-amber-200'
      : p.startsWith('A')
        ? 'border-cyan-400/50 bg-cyan-500/15 text-cyan-200'
        : 'border-slate-500/50 bg-slate-700/40 text-slate-300'
  return (
    <span className={`rounded border px-1.5 py-0.5 text-[11px] font-bold leading-none ${cls}`}>
      {priority || 'A'}
    </span>
  )
}

function AugmentTierColumn({
  title,
  rarity,
  items,
  catalog,
}: {
  title: string
  rarity: 'prismatic' | 'gold' | 'silver'
  items: PriorityAugment[]
  catalog: CatalogIndex
}) {
  const accent =
    rarity === 'prismatic'
      ? 'text-cyan-300 border-cyan-400/30'
      : rarity === 'gold'
        ? 'text-amber-300 border-amber-400/30'
        : 'text-slate-300 border-slate-400/30'

  return (
    <div className={`rounded-xl border bg-[#091222]/85 p-3.5 ${accent}`}>
      <div className="mb-2.5 flex items-center justify-between">
        <span className="text-xs font-semibold tracking-wider uppercase">{title}</span>
        <span className="text-[11px] text-slate-400">{items?.length || 0} 推荐</span>
      </div>
      {!items || items.length === 0 ? (
        <p className="text-xs text-slate-500">暂无特定必选</p>
      ) : (
        <div className="space-y-2.5">
          {items.map((aug, i) => {
            const asset = catalog.findAugment(aug.name)
            const card = (
              <div className="flex items-start gap-2.5 rounded-lg border border-white/5 bg-[#0e1a2f]/90 p-2.5 transition hover:border-[#c8aa6e]/40">
                <AugmentIcon augment={asset} rarityOverride={rarity} size="md" />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-1.5">
                    <span className="truncate text-sm font-semibold text-[#f0e6d2]">{aug.name}</span>
                    <PriorityBadge priority={aug.priority} />
                  </div>
                  <p className="mt-1 text-xs leading-relaxed text-slate-300">{aug.reason}</p>
                </div>
              </div>
            )
            if (!asset?.description) {
              return <div key={`${aug.name}-${i}`}>{card}</div>
            }
            return (
              <HoverTooltip
                key={`${aug.name}-${i}`}
                inline={false}
                width={276}
                content={
                  <div>
                    <div className="mb-1 font-semibold text-[#c8aa6e]">{asset.name} 机制说明</div>
                    <div className="text-[11px] text-slate-300">{asset.description}</div>
                  </div>
                }
              >
                {card}
              </HoverTooltip>
            )
          })}
        </div>
      )}
    </div>
  )
}

export function ChampionGuideCard({
  guide,
  catalog,
}: {
  guide: ChampionGuideOutput
  catalog: CatalogIndex
}) {
  const champAsset = catalog.findChampion(guide.champion_name)

  return (
    <div className="hex-card space-y-4 rounded-2xl p-3.5 shadow-xl sm:space-y-5 sm:p-5">
      {/* 头部：英雄头像 + 梯度 + 总结 */}
      <div className="flex flex-wrap items-center gap-3 border-b border-[#c8aa6e]/20 pb-3.5 sm:gap-4 sm:pb-4">
        <ChampionAvatar champion={champAsset} fallbackName={guide.champion_name} size="lg" showTier />
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2 sm:gap-2.5">
            <h3 className="text-lg font-bold tracking-wide text-[#f0e6d2] sm:text-xl">{guide.champion_name}</h3>
            {guide.tier && (
              <span className="rounded-md border border-[#c8aa6e]/55 bg-[#c8aa6e]/15 px-2 py-0.5 text-xs font-bold text-[#f0d89d]">
                强度 {guide.tier}
              </span>
            )}
            {champAsset?.win_rate && (
              <span className="rounded-md border border-[#0ac8b9]/40 bg-[#0ac8b9]/10 px-2 py-0.5 text-xs font-medium text-[#5eead4]">
                当前版本胜率 {champAsset.win_rate}
              </span>
            )}
          </div>
          {guide.summary && (
            <p className="mt-1.5 text-sm leading-relaxed text-slate-300">{guide.summary}</p>
          )}
        </div>
      </div>

      {/* 一、分位阶优先海克斯 */}
      <div>
        <div className="mb-3 flex items-center gap-2 text-sm font-semibold text-[#c8aa6e]">
          <Sparkles className="h-4 w-4 text-[#0ac8b9]" />
          <span>优先海克斯选择</span>
        </div>
        <div className="grid gap-3 md:grid-cols-3">
          <AugmentTierColumn
            title="棱彩海克斯"
            rarity="prismatic"
            items={guide.priority_augments?.prismatic ?? []}
            catalog={catalog}
          />
          <AugmentTierColumn
            title="黄金海克斯"
            rarity="gold"
            items={guide.priority_augments?.gold ?? []}
            catalog={catalog}
          />
          <AugmentTierColumn
            title="白银海克斯"
            rarity="silver"
            items={guide.priority_augments?.silver ?? []}
            catalog={catalog}
          />
        </div>
      </div>

      {/* 二、核心海克斯联动组合 */}
      {guide.augment_combos && guide.augment_combos.length > 0 && (
        <div>
          <div className="mb-3 flex items-center gap-2 text-sm font-semibold text-[#c8aa6e]">
            <Swords className="h-4 w-4 text-[#0ac8b9]" />
            <span>海克斯核心联动流派</span>
          </div>
          <div className="grid gap-3 md:grid-cols-2">
            {guide.augment_combos.map((combo, idx) => (
              <div
                key={`${combo.combo_name}-${idx}`}
                className="rounded-xl border border-[#0ac8b9]/25 bg-[#091526]/90 p-4"
              >
                <div className="font-semibold text-[#f0e6d2]">{combo.combo_name}</div>
                <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
                  {combo.augments?.map((augName, aIdx) => {
                    const asset = catalog.findAugment(augName)
                    return (
                      <div key={`${augName}-${aIdx}`} className="inline-flex items-center gap-1.5">
                        {aIdx > 0 && <span className="text-xs font-bold text-[#c8aa6e]">+</span>}
                        <span className="inline-flex items-center gap-1.5 rounded-lg border border-white/10 bg-[#112038] px-2 py-1 text-xs font-medium text-[#f0e6d2]">
                          <AugmentIcon augment={asset} size="sm" />
                          <span>{augName}</span>
                        </span>
                      </div>
                    )
                  })}
                </div>
                <p className="mt-2.5 text-xs leading-relaxed text-slate-300">
                  {combo.synergy_mechanism}
                </p>
                {combo.recommended_items && combo.recommended_items.length > 0 && (
                  <div className="mt-3 flex flex-wrap items-center gap-1.5 border-t border-white/5 pt-2.5">
                    <span className="text-[11px] text-slate-400">配套装备：</span>
                    {combo.recommended_items.map((it, iIdx) => (
                      <ItemChip key={`${it}-${iIdx}`} item={catalog.findItem(it)} name={it} />
                    ))}
                  </div>
                )}
              </div>
            ))}
          </div>
        </div>
      )}

      {/* 三、双套出装：高胜率稳健 + 整活快乐流 */}
      <div className="grid gap-4 lg:grid-cols-5">
        {/* 高胜率出装 */}
        {guide.builds?.high_winrate && (
          <div className="rounded-xl border border-[#c8aa6e]/30 bg-[#0a1527]/90 p-4 lg:col-span-3">
            <div className="mb-3 flex items-center gap-2">
              <Trophy className="h-4 w-4 text-amber-400" />
              <span className="text-sm font-semibold text-[#f0e6d2]">
                高胜率推荐：{guide.builds.high_winrate.name}
              </span>
            </div>

            <div className="space-y-3">
              {/* 出门装 + 鞋子 */}
              <div className="flex flex-wrap items-center gap-3 text-xs">
                {guide.builds.high_winrate.starter_items?.length > 0 && (
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="text-slate-400">出门：</span>
                    {guide.builds.high_winrate.starter_items.map((it, i) => (
                      <ItemChip key={`${it}-${i}`} item={catalog.findItem(it)} name={it} />
                    ))}
                  </div>
                )}
                {guide.builds.high_winrate.boots && (
                  <div className="flex items-center gap-1.5">
                    <span className="text-slate-400">鞋子：</span>
                    <ItemChip
                      item={catalog.findItem(guide.builds.high_winrate.boots)}
                      name={guide.builds.high_winrate.boots}
                    />
                  </div>
                )}
              </div>

              {/* 核心三件套 */}
              {guide.builds.high_winrate.core_items?.length > 0 && (
                <div>
                  <div className="mb-1.5 text-xs text-slate-400">核心出装顺序</div>
                  <div className="flex flex-wrap items-center gap-2">
                    {guide.builds.high_winrate.core_items.map((it, i) => (
                      <div key={`${it}-${i}`} className="inline-flex items-center gap-2">
                        {i > 0 && <ArrowRight className="h-3.5 w-3.5 text-[#c8aa6e]/70" />}
                        <ItemChip item={catalog.findItem(it)} name={it} />
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {/* 针对性变阵 */}
              {guide.builds.high_winrate.situational_items?.length > 0 && (
                <div className="space-y-2 border-t border-white/5 pt-2.5">
                  <div className="text-xs text-slate-400">针对敌方阵容变阵</div>
                  {guide.builds.high_winrate.situational_items.map((sit, i) => (
                    <div
                      key={`${sit.condition}-${i}`}
                      className="flex flex-wrap items-center gap-2 rounded-lg bg-[#0e1b31] px-2.5 py-2 text-xs"
                    >
                      <span className="font-medium text-[#c8aa6e]">{sit.condition}</span>
                      <div className="flex flex-wrap items-center gap-1.5">
                        {sit.items?.map((it, j) => (
                          <ItemChip key={`${it}-${j}`} item={catalog.findItem(it)} name={it} />
                        ))}
                      </div>
                      {sit.reason && <span className="text-slate-400">· {sit.reason}</span>}
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}

        {/* 整活流派 */}
        {guide.builds?.fun_build && (
          <div className="rounded-xl border border-fuchsia-400/25 bg-[#12122a]/85 p-4 lg:col-span-2">
            <div className="mb-3 flex items-center gap-2">
              <Flame className="h-4 w-4 text-fuchsia-400" />
              <span className="text-sm font-semibold text-fuchsia-100">
                整活流派：{guide.builds.fun_build.name}
              </span>
            </div>

            {guide.builds.fun_build.required_augments?.length > 0 && (
              <div className="mb-3">
                <div className="mb-1.5 text-xs text-slate-400">关键前置海克斯</div>
                <div className="flex flex-wrap gap-1.5">
                  {guide.builds.fun_build.required_augments.map((augName, i) => (
                    <span
                      key={`${augName}-${i}`}
                      className="inline-flex items-center gap-1.5 rounded-lg border border-fuchsia-400/30 bg-fuchsia-950/35 px-2 py-1 text-xs text-fuchsia-100"
                    >
                      <AugmentIcon augment={catalog.findAugment(augName)} size="sm" />
                      <span>{augName}</span>
                    </span>
                  ))}
                </div>
              </div>
            )}

            {guide.builds.fun_build.core_items?.length > 0 && (
              <div className="mb-3">
                <div className="mb-1.5 text-xs text-slate-400">整活核心装备</div>
                <div className="flex flex-wrap gap-1.5">
                  {guide.builds.fun_build.core_items.map((it, i) => (
                    <ItemChip key={`${it}-${i}`} item={catalog.findItem(it)} name={it} />
                  ))}
                </div>
              </div>
            )}

            {guide.builds.fun_build.how_to_play && (
              <p className="text-xs leading-relaxed text-slate-300">
                <span className="font-semibold text-fuchsia-200">玩法思路：</span>
                {guide.builds.fun_build.how_to_play}
              </p>
            )}
            {guide.builds.fun_build.risk && (
              <p className="mt-2 rounded-lg border border-amber-500/20 bg-amber-950/25 px-2.5 py-1.5 text-xs text-amber-200/90">
                风险提示：{guide.builds.fun_build.risk}
              </p>
            )}
          </div>
        )}
      </div>

      {guide.uncertain_notes && guide.uncertain_notes.length > 0 && (
        <div className="flex items-start gap-2 rounded-lg border border-slate-700/60 bg-slate-900/60 px-3 py-2 text-xs text-slate-400">
          <ShieldAlert className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-400/80" />
          <div>{guide.uncertain_notes.join('；')}</div>
        </div>
      )}
    </div>
  )
}
