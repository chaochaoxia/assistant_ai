import type { AssetCatalog, AugmentAsset, ChampionAsset, ItemAsset } from '../types/api'

export type InlineSegment =
  | { type: 'text'; value: string }
  | { type: 'champion'; label: string; asset: ChampionAsset }
  | { type: 'augment'; label: string; asset: AugmentAsset }
  | { type: 'item'; label: string; asset: ItemAsset }

type IndexedEntity =
  | { kind: 'augment'; asset: AugmentAsset }
  | { kind: 'item'; asset: ItemAsset }
  | { kind: 'champion'; asset: ChampionAsset }

function normalizeLookup(raw: string): string {
  return raw
    .trim()
    .replace(/^[【「『《[\s]+|[】」』》\]\s]+$/g, '')
    .replace(/（[^）]*）|\([^)]*\)/g, '')
    .trim()
    .toLowerCase()
}

function escapeRegExp(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

// 过滤容易误伤普通中文句子的超短或高频普通词
const INLINE_STOP_TERMS = new Set([
  '点燃',
  '闪现',
  '治疗',
  '屏障',
  '疾跑',
  '虚弱',
  '净化',
  '雪球',
  '标记',
  '护盾',
  '攻击',
  '防御',
  '加速',
  '坦克',
  '战士',
  '法师',
  '射手',
  '刺客',
  '辅助',
  '大招',
  '技能',
  '装备',
  '英雄',
  '海克斯',
])

function cleanRiotMarkup(raw?: string): string {
  if (!raw) return ''
  return raw
    .replace(/\[\/?stat(?::[^\]]+)?\]/g, '')
    .replace(/<br\s*\/?>/gi, '\n')
    .replace(/<\/?[a-zA-Z][a-zA-Z0-9_-]*(?:\s+[^>]*)?\/?>/g, '')
    .trim()
}

export class CatalogIndex {
  readonly raw: AssetCatalog
  private championMap = new Map<string, ChampionAsset>()
  private augmentMap = new Map<string, AugmentAsset>()
  private itemMap = new Map<string, ItemAsset>()
  private inlineLookup = new Map<string, IndexedEntity>()
  private inlineRegex: RegExp | null = null

  constructor(catalog: AssetCatalog) {
    this.raw = {
      ...catalog,
      augments: catalog.augments.map((aug) => ({
        ...aug,
        description: cleanRiotMarkup(aug.description),
      })),
    }

    for (const ch of this.raw.champions) {
      const keys = [ch.id, ch.name, ch.title, ch.full_name, ch.en_name, ...(ch.aliases ?? [])]
      for (const k of keys) {
        const nk = normalizeLookup(k)
        if (nk && !this.championMap.has(nk)) {
          this.championMap.set(nk, ch)
        }
      }
    }

    for (const aug of this.raw.augments) {
      const keys = [aug.id, aug.name, aug.en_name]
      for (const k of keys) {
        const nk = normalizeLookup(k)
        if (nk && !this.augmentMap.has(nk)) {
          this.augmentMap.set(nk, aug)
        }
      }
    }

    for (const it of catalog.items) {
      const keys = [it.id, it.name, it.en_name]
      for (const k of keys) {
        const nk = normalizeLookup(k)
        if (nk && !this.itemMap.has(nk)) {
          this.itemMap.set(nk, it)
        }
      }
    }

    this.buildInlineMatcher()
  }

  private buildInlineMatcher(): void {
    // 优先级：海克斯 > 装备 > 英雄（长词优先匹配）
    const terms: string[] = []
    const register = (term: string, entity: IndexedEntity) => {
      const clean = term.trim()
      if (clean.length < 2) return
      // 纯英文短词容易误伤，至少 4 个字符
      if (/^[a-zA-Z0-9\s'-]+$/.test(clean) && clean.length < 4) return
      if (INLINE_STOP_TERMS.has(clean)) return
      const key = clean.toLowerCase()
      if (this.inlineLookup.has(key)) return
      this.inlineLookup.set(key, entity)
      terms.push(clean)
    }

    for (const aug of this.raw.augments) {
      register(aug.name, {
        kind: 'augment',
        asset: { ...aug, description: cleanRiotMarkup(aug.description) },
      })
    }
    for (const it of this.raw.items) {
      register(it.name, { kind: 'item', asset: it })
    }
    for (const ch of this.raw.champions) {
      register(ch.full_name, { kind: 'champion', asset: ch })
      register(ch.name, { kind: 'champion', asset: ch })
    }

    if (terms.length === 0) return
    terms.sort((a, b) => b.length - a.length)
    this.inlineRegex = new RegExp(`(${terms.map(escapeRegExp).join('|')})`, 'g')
  }

  findChampion(name?: string): ChampionAsset | undefined {
    if (!name) return undefined
    const nk = normalizeLookup(name)
    if (!nk) return undefined
    const exact = this.championMap.get(nk)
    if (exact) return exact
    if (nk.includes('·')) {
      for (const part of nk.split('·')) {
        const hit = this.championMap.get(part.trim())
        if (hit) return hit
      }
    }
    return this.raw.champions.find(
      (c) =>
        c.name.toLowerCase().includes(nk) ||
        c.full_name.toLowerCase().includes(nk) ||
        nk.includes(c.name.toLowerCase()),
    )
  }

  findAugment(name?: string): AugmentAsset | undefined {
    if (!name) return undefined
    const nk = normalizeLookup(name)
    if (!nk) return undefined
    const exact = this.augmentMap.get(nk)
    if (exact) return exact
    return this.raw.augments.find((a) => {
      const an = a.name.toLowerCase()
      return an === nk || (nk.length >= 2 && (an.includes(nk) || nk.includes(an)))
    })
  }

  findItem(name?: string): ItemAsset | undefined {
    if (!name) return undefined
    const nk = normalizeLookup(name)
    if (!nk) return undefined
    const exact = this.itemMap.get(nk)
    if (exact) return exact
    return this.raw.items.find((it) => {
      const iname = it.name.toLowerCase()
      return iname === nk || (nk.length >= 2 && (iname.includes(nk) || nk.includes(iname)))
    })
  }

  segmentText(text: string): InlineSegment[] {
    if (!this.inlineRegex || !text) {
      return [{ type: 'text', value: text }]
    }

    const segments: InlineSegment[] = []
    let lastIndex = 0
    this.inlineRegex.lastIndex = 0

    let match: RegExpExecArray | null
    while ((match = this.inlineRegex.exec(text)) !== null) {
      const matchedText = match[0]
      const start = match.index
      if (start > lastIndex) {
        segments.push({ type: 'text', value: text.slice(lastIndex, start) })
      }
      const entity = this.inlineLookup.get(matchedText.toLowerCase())
      if (entity) {
        if (entity.kind === 'augment') {
          segments.push({ type: 'augment', label: matchedText, asset: entity.asset })
        } else if (entity.kind === 'item') {
          segments.push({ type: 'item', label: matchedText, asset: entity.asset })
        } else {
          segments.push({ type: 'champion', label: matchedText, asset: entity.asset })
        }
      } else {
        segments.push({ type: 'text', value: matchedText })
      }
      lastIndex = start + matchedText.length
    }

    if (lastIndex < text.length) {
      segments.push({ type: 'text', value: text.slice(lastIndex) })
    }
    return segments
  }
}

export const EMPTY_CATALOG: AssetCatalog = {
  patch: '',
  champions: [],
  augments: [],
  items: [],
  bands: [
    { name: 'K/DA', desc: '抢卡与高频刷新乐队' },
    { name: '真实伤害', desc: '锻造器与属性成长乐队' },
    { name: '五杀摇滚', desc: '单技能极效强化乐队' },
    { name: '命令行', desc: '海克斯升阶与质变乐队' },
    { name: '太空律动', desc: '开局经济与滚雪球乐队' },
    { name: '心之钢', desc: '心之钢贴纸叠层乐队' },
    { name: '咖啡甜心', desc: '血包续航与移速乐队' },
    { name: '小蜜蜂', desc: '蜂蜜召唤与弹射乐队' },
  ],
}
