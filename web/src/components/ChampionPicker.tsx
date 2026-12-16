import { useMemo, useState } from 'react'
import { Search, X } from 'lucide-react'
import type { CatalogIndex } from '../lib/catalog'
import type { ChampionAsset } from '../types/api'
import { ChampionAvatar } from './EntityBadge'

export function ChampionPicker({
  catalog,
  value,
  onChange,
  placeholder = '输入英雄名或外号搜索（如：卡莎、螃蟹、亚索）...',
}: {
  catalog: CatalogIndex
  value: string
  onChange: (name: string) => void
  placeholder?: string
}) {
  const [query, setQuery] = useState('')
  const [open, setOpen] = useState(false)

  const selected = useMemo(() => catalog.findChampion(value), [catalog, value])

  const filtered = useMemo<ChampionAsset[]>(() => {
    const q = query.trim().toLowerCase()
    const list = catalog.raw.champions
    if (!q) return list.slice(0, 24)
    return list
      .filter((c) => {
        if (
          c.name.toLowerCase().includes(q) ||
          c.title.toLowerCase().includes(q) ||
          c.full_name.toLowerCase().includes(q) ||
          c.en_name.toLowerCase().includes(q) ||
          c.id.toLowerCase().includes(q)
        ) {
          return true
        }
        return (c.aliases ?? []).some((a) => a.toLowerCase().includes(q))
      })
      .slice(0, 24)
  }, [catalog, query])

  return (
    <div className="relative">
      <div className="flex items-center gap-2 rounded-xl border border-[#c8aa6e]/30 bg-[#0b1527] px-3 py-2 focus-within:border-[#0ac8b9]/65">
        {selected ? (
          <ChampionAvatar champion={selected} size="xs" />
        ) : (
          <Search className="h-4 w-4 shrink-0 text-slate-400" />
        )}
        <input
          value={open ? query : value}
          onFocus={() => {
            setQuery(value)
            setOpen(true)
          }}
          onBlur={() => {
            // 失焦时自动清理首尾多余空格并延迟关闭下拉列表（留出点击候选卡片的时间）
            setTimeout(() => {
              const trimmed = query.trim()
              if (trimmed !== value) {
                onChange(trimmed)
              }
              setQuery(trimmed)
              setOpen(false)
            }, 180)
          }}
          onKeyDown={(e) => {
            if (e.key === 'Escape') {
              setOpen(false)
              return
            }
            if (e.key === 'Enter' && open && filtered.length > 0) {
              e.preventDefault()
              const top = filtered[0]
              onChange(top.name)
              setQuery(top.name)
              setOpen(false)
            }
          }}
          onChange={(e) => {
            const raw = e.target.value
            const trimmed = raw.trim()
            setQuery(raw)
            // 已精确命中某位英雄时，仅敲末尾空格不覆盖标准名也不遮挡下方按钮
            if (selected && trimmed === selected.name && raw !== trimmed) {
              onChange(selected.name)
              setOpen(false)
              return
            }
            onChange(trimmed)
            setOpen(true)
          }}
          placeholder={placeholder}
          className="w-full bg-transparent text-sm text-[#f0e6d2] placeholder-slate-500 outline-none"
        />
        {value && (
          <button
            type="button"
            onClick={() => {
              onChange('')
              setQuery('')
            }}
            className="text-slate-400 hover:text-white"
          >
            <X className="h-4 w-4" />
          </button>
        )}
      </div>

      {open && filtered.length > 0 && (
        <div className="absolute left-0 right-0 top-full z-40 mt-2 max-h-60 overflow-y-auto rounded-xl border border-[#c8aa6e]/35 bg-[#081224]/98 p-2 shadow-2xl backdrop-blur sm:max-h-72">
          <div className="mb-1.5 px-1 text-[11px] text-slate-400">
            {query ? `匹配到 ${filtered.length} 位英雄` : '当前版本热门梯队英雄（可直接输入搜索）'}
          </div>
          <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-3">
            {filtered.map((ch) => (
              <button
                key={ch.id}
                type="button"
                onMouseDown={(e) => {
                  e.preventDefault()
                  onChange(ch.name)
                  setQuery(ch.name)
                  setOpen(false)
                }}
                onClick={() => {
                  onChange(ch.name)
                  setQuery(ch.name)
                  setOpen(false)
                }}
                className="flex items-center gap-2 rounded-lg border border-white/5 bg-[#0e1b30] px-2 py-2 text-left transition hover:border-[#0ac8b9]/50 hover:bg-[#132540] active:bg-[#183052] sm:py-1.5"
              >
                <ChampionAvatar champion={ch} size="sm" showTier />
                <div className="min-w-0 flex-1">
                  <div className="truncate text-xs font-semibold text-[#f0e6d2]">{ch.name}</div>
                  <div className="truncate text-[10px] text-slate-400">
                    {ch.win_rate ? `胜率 ${ch.win_rate}` : ch.title}
                  </div>
                </div>
              </button>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}
