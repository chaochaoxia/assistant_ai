export interface ApiResponse<T> {
  code: number
  message: string
  data: T
  request_id?: string
}

export interface HealthStatus {
  status: string
  database: string
  redis: string
  mcp: string
  auth_enabled: boolean
  prompt_count: number
}

export interface ModelOption {
  id: string
  label: string
  supports_vision: boolean
  description: string
}

export interface ModelCatalog {
  default_chat_model: string
  default_guide_model: string
  vision_model: string
  models: ModelOption[]
}

export interface SeasonMechanicOption {
  name: string
  desc: string
}

export interface SeasonProfile {
  version: string
  season_name: string
  app_title: string
  chat_title: string
  mechanic_label: string
  mechanic_desc: string
  mechanic_options: SeasonMechanicOption[]
  mechanic_aliases: Record<string, string>
  removed_augments: string[]
  extra_rules: string
  quick_prompts: string[]
  is_active: boolean
  updated_at?: string
}

export interface User {
  id: string
  username: string
  nickname: string
  role: 'user' | 'admin' | string
  status: number
  created_at: string
}

export interface AuthResult {
  token: string
  expires_at: string
  user: User
}

export interface GuestFeatureQuota {
  used: number
  limit: number
  remaining: number
}

export interface GuestQuotaStatus {
  is_guest: boolean
  limit: number
  chat: GuestFeatureQuota
  champion_guide: GuestFeatureQuota
  augment_pick: GuestFeatureQuota
}

export interface ChampionAsset {
  id: string
  name: string
  title: string
  full_name: string
  en_name: string
  tier: string
  win_rate: string
  icon: string
  aliases?: string[]
}

export interface AugmentAsset {
  id: string
  name: string
  en_name: string
  rarity: 'prismatic' | 'gold' | 'silver' | string
  rarity_zh: string
  description: string
  icon: string
}

export interface ItemAsset {
  id: string
  name: string
  en_name: string
  icon: string
}

export interface BandAsset {
  name: string
  desc: string
}

export interface AssetCatalog {
  patch: string
  champions: ChampionAsset[]
  augments: AugmentAsset[]
  items: ItemAsset[]
  bands: BandAsset[]
}

export interface Attachment {
  id: string
  file_name: string
  mime_type: string
  size_bytes: number
  created_at: string
}

export interface MessageAttachmentRef {
  id: string
  file_name: string
  mime_type: string
}

export interface Conversation {
  id: string
  user_id: string
  title: string
  scene: 'chat' | 'champion_guide' | 'augment_pick' | string
  champion: string
  metadata?: {
    band?: string
    enemy_comp?: string
  }
  created_at: string
  updated_at: string
}

export interface Message {
  id: string
  conversation_id: string
  role: 'user' | 'assistant' | 'system'
  content: string
  structured_data?: ChampionGuideOutput | AugmentPickOutput | null
  attachments?: MessageAttachmentRef[]
  model?: string
  total_tokens?: number
  created_at: string
}

export interface PriorityAugment {
  name: string
  priority: string
  reason: string
}

export interface AugmentCombo {
  combo_name: string
  augments: string[]
  synergy_mechanism: string
  recommended_items: string[]
}

export interface SituationalItem {
  condition: string
  items: string[]
  reason: string
}

export interface ChampionGuideOutput {
  champion_name: string
  tier: string
  summary: string
  priority_augments: {
    prismatic: PriorityAugment[]
    gold: PriorityAugment[]
    silver: PriorityAugment[]
  }
  augment_combos: AugmentCombo[]
  builds: {
    high_winrate: {
      name: string
      starter_items: string[]
      boots: string
      core_items: string[]
      situational_items: SituationalItem[]
    }
    fun_build: {
      name: string
      required_augments: string[]
      core_items: string[]
      how_to_play: string
      risk: string
    }
  }
  uncertain_notes?: string[]
}

export interface AugmentOptionReview {
  name: string
  score: number
  verdict: string
  reason: string
}

export interface NextItemSuggestion {
  item: string
  reason: string
}

export interface AugmentPickOutput {
  champion_name: string
  tier: string
  best_pick: string
  ranking: string[]
  one_line_verdict: string
  should_reroll: boolean
  reroll_reason: string
  options_analysis: AugmentOptionReview[]
  next_items: NextItemSuggestion[]
  pivot_to_fun_build: boolean
  fun_build_hint: string
  uncertain_notes?: string[]
}

export interface KnowledgeDocument {
  id: string
  visibility: 'public' | 'private'
  doc_type: 'static' | 'dynamic_champion' | 'user_note' | string
  patch_version?: string
  entity_key?: string
  title: string
  source: string
  chunk_count: number
  status: 'ready' | 'indexing' | 'failed' | 'stale' | string
  created_at: string
  updated_at: string
}

export interface RetrievedChunk {
  id: string
  document_id: string
  visibility: string
  heading: string
  content: string
  score: number
}

export interface PatchSyncResult {
  patch: string
  stale_marked: number
}
