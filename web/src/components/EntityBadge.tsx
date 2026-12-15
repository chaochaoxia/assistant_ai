import { useState } from 'react'
import { Sparkles, Shield, Swords } from 'lucide-react'
import type { AugmentAsset, ChampionAsset, ItemAsset } from '../types/api'
import { HoverTooltip } from './HoverTooltip'

function rarityStyles(rarity?: string) {
  switch ((rarity || '').toLowerCase()) {
    case 'prismatic':
    case '棱彩':
      return {
        ring: 'prismatic-ring',
        badge: 'border-cyan-400/50 bg-cyan-950/50 text-cyan-200',
        pill: 'bg-gradient-to-r from-cyan-500/20 via-fuchsia-500/20 to-amber-400/20 border-cyan-300/40 text-cyan-100',
        label: '棱彩',
      }
    case 'gold':
    case '黄金':
      return {
        ring: 'gold-ring',
        badge: 'border-amber-400/50 bg-amber-950/45 text-amber-200',
        pill: 'bg-amber-500/15 border-amber-400/40 text-amber-100',
        label: '黄金',
      }
    default:
      return {
        ring: 'silver-ring',
        badge: 'border-slate-400/45 bg-slate-800/70 text-slate-200',
        pill: 'bg-slate-600/25 border-slate-400/35 text-slate-100',
        label: '白银',
      }
  }
}

export function ChampionAvatar({
  champion,
  fallbackName,
  size = 'md',
  showTier = false,
}: {
  champion?: ChampionAsset
  fallbackName?: string
  size?: 'xs' | 'sm' | 'md' | 'lg'
  showTier?: boolean
}) {
  const [imgErr, setImgErr] = useState(false)
  const sizeClass = {
    xs: 'w-5 h-5 text-[10px]',
    sm: 'w-8 h-8 text-xs',
    md: 'w-11 h-11 text-sm',
    lg: 'w-16 h-16 text-lg',
  }[size]

  const label = champion?.name || fallbackName || '?'

  return (
    <div className="relative inline-flex shrink-0 items-center justify-center">
      <div
        className={`${sizeClass} overflow-hidden rounded-full border border-[#c8aa6e]/55 bg-[#0f1d34] shadow-inner`}
      >
        {champion?.icon && !imgErr ? (
          <img
            src={champion.icon}
            alt={label}
            loading="lazy"
            onError={() => setImgErr(true)}
            className="h-full w-full object-cover"
          />
        ) : (
          <div className="flex h-full w-full items-center justify-center font-semibold text-[#c8aa6e]">
            {label.slice(0, 1)}
          </div>
        )}
      </div>
      {showTier && champion?.tier && (
        <span className="absolute -bottom-1 -right-1 rounded border border-[#c8aa6e]/70 bg-[#081120] px-1 text-[10px] font-bold leading-tight text-[#f0e6d2]">
          {champion.tier}
        </span>
      )}
    </div>
  )
}

export function AugmentIcon({
  augment,
  rarityOverride,
  size = 'md',
}: {
  augment?: AugmentAsset
  rarityOverride?: string
  size?: 'xs' | 'sm' | 'md' | 'lg'
}) {
  const [imgErr, setImgErr] = useState(false)
  const st = rarityStyles(rarityOverride || augment?.rarity)
  const dim = {
    xs: 'w-4 h-4',
    sm: 'w-7 h-7',
    md: 'w-10 h-10',
    lg: 'w-12 h-12',
  }[size]

  return (
    <div className={`${dim} ${st.ring} shrink-0 rounded-lg p-[1.5px] shadow-sm`}>
      <div className="flex h-full w-full items-center justify-center overflow-hidden rounded-[6px] bg-[#0a1324]">
        {augment?.icon && !imgErr ? (
          <img
            src={augment.icon}
            alt={augment.name}
            loading="lazy"
            onError={() => setImgErr(true)}
            className="h-full w-full object-cover"
          />
        ) : (
          <Sparkles className="h-3/5 w-3/5 text-[#c8aa6e]" />
        )}
      </div>
    </div>
  )
}

export function ItemIcon({
  item,
  fallbackName,
  size = 'md',
}: {
  item?: ItemAsset
  fallbackName?: string
  size?: 'xs' | 'sm' | 'md' | 'lg'
}) {
  const [imgErr, setImgErr] = useState(false)
  const dim = {
    xs: 'w-4 h-4 rounded',
    sm: 'w-7 h-7 rounded-md',
    md: 'w-10 h-10 rounded-lg',
    lg: 'w-12 h-12 rounded-lg',
  }[size]

  return (
    <div
      className={`${dim} shrink-0 overflow-hidden border border-[#c8aa6e]/45 bg-[#0c1629] flex items-center justify-center`}
      title={item?.name || fallbackName}
    >
      {item?.icon && !imgErr ? (
        <img
          src={item.icon}
          alt={item.name}
          loading="lazy"
          onError={() => setImgErr(true)}
          className="h-full w-full object-cover"
        />
      ) : (
        <Swords className="h-3/5 w-3/5 text-[#c8aa6e]/80" />
      )}
    </div>
  )
}

export function ItemChip({ item, name }: { item?: ItemAsset; name: string }) {
  return (
    <span className="inline-flex items-center gap-1.5 rounded-lg border border-[#c8aa6e]/25 bg-[#0d192d] px-2 py-1 text-xs text-[#f0e6d2] transition hover:border-[#c8aa6e]/55">
      <ItemIcon item={item} fallbackName={name} size="sm" />
      <span className="font-medium">{name}</span>
    </span>
  )
}

/**
 * 在自由多轮对话 Markdown 中内联渲染的「小图标 + 名称徽章」，悬停可查看海克斯说明/英雄胜率。
 */
export function InlineEntityPill({
  kind,
  label,
  champion,
  augment,
  item,
}: {
  kind: 'champion' | 'augment' | 'item'
  label: string
  champion?: ChampionAsset
  augment?: AugmentAsset
  item?: ItemAsset
}) {
  if (kind === 'augment' && augment) {
    const st = rarityStyles(augment.rarity)
    const pill = (
      <span
        className={`mx-0.5 inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[0.84em] font-medium leading-tight ${st.pill}`}
      >
        <AugmentIcon augment={augment} size="xs" />
        <span>{label}</span>
      </span>
    )
    if (!augment.description) return pill
    return (
      <HoverTooltip
        width={272}
        content={
          <div>
            <div className="mb-1 flex items-center gap-1.5 font-semibold text-[#f0e6d2]">
              <AugmentIcon augment={augment} size="sm" />
              <span>
                {augment.name}
                <span className="ml-1.5 text-[10px] font-normal text-[#c8aa6e]">
                  [{augment.rarity_zh || st.label}]
                </span>
              </span>
            </div>
            <div className="text-[11px] text-slate-300">{augment.description}</div>
          </div>
        }
      >
        {pill}
      </HoverTooltip>
    )
  }

  if (kind === 'item' && item) {
    return (
      <span className="mx-0.5 inline-flex items-center gap-1 rounded-md border border-[#c8aa6e]/35 bg-[#121f36] px-1.5 py-0.5 align-middle text-[0.84em] font-medium leading-tight text-[#f3e5c3]">
        <ItemIcon item={item} fallbackName={label} size="xs" />
        <span>{label}</span>
      </span>
    )
  }

  if (kind === 'champion' && champion) {
    const pill = (
      <span className="mx-0.5 inline-flex items-center gap-1 rounded-md border border-[#0ac8b9]/35 bg-[#0a2233] px-1.5 py-0.5 text-[0.84em] font-medium leading-tight text-cyan-100">
        <ChampionAvatar champion={champion} size="xs" />
        <span>{label}</span>
      </span>
    )
    if (!champion.tier && !champion.win_rate) return pill
    return (
      <HoverTooltip
        width={220}
        content={
          <div className="flex items-center gap-2">
            <ChampionAvatar champion={champion} size="sm" />
            <div>
              <div className="font-semibold text-[#f0e6d2]">{champion.full_name}</div>
              <div className="text-[11px] text-slate-300">
                {champion.tier && <span className="text-[#c8aa6e]">梯队 {champion.tier}</span>}
                {champion.win_rate && (
                  <span className="ml-2 text-[#0ac8b9]">胜率 {champion.win_rate}</span>
                )}
              </div>
            </div>
          </div>
        }
      >
        {pill}
      </HoverTooltip>
    )
  }

  return (
    <span className="inline-flex items-center gap-1">
      <Shield className="h-3 w-3 text-[#c8aa6e]" />
      {label}
    </span>
  )
}
