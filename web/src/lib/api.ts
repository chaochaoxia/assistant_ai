import type {
  ApiResponse,
  AssetCatalog,
  Attachment,
  AugmentPickOutput,
  AuthResult,
  ChampionGuideOutput,
  Conversation,
  GuestQuotaStatus,
  HealthStatus,
  KnowledgeDocument,
  Message,
  ModelCatalog,
  PatchSyncResult,
  RetrievedChunk,
  SeasonProfile,
  User,
} from '../types/api'

const TOKEN_STORAGE_KEY = 'hextech_aram_jwt_token'
export const CODE_GUEST_QUOTA_EXCEEDED = 42901

export class ApiError extends Error {
  code: number
  httpStatus: number

  constructor(message: string, code: number, httpStatus: number) {
    super(message)
    this.name = 'ApiError'
    this.code = code
    this.httpStatus = httpStatus
  }
}

export function getToken(): string {
  return localStorage.getItem(TOKEN_STORAGE_KEY) || ''
}

export function setToken(token: string): void {
  if (token) {
    localStorage.setItem(TOKEN_STORAGE_KEY, token)
  } else {
    localStorage.removeItem(TOKEN_STORAGE_KEY)
  }
}

function buildHeaders(extra?: HeadersInit): Headers {
  const headers = new Headers(extra)
  const token = getToken()
  if (token && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${token}`)
  }
  return headers
}

async function apiFetch<T>(url: string, init?: RequestInit): Promise<T> {
  const hadToken = Boolean(getToken())
  const headers = buildHeaders(init?.headers)
  if (init?.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }

  const resp = await fetch(url, { ...init, headers })
  if (resp.status === 401 && hadToken) {
    setToken('')
  }
  const text = await resp.text()
  let parsed: ApiResponse<T> | null = null
  try {
    parsed = JSON.parse(text) as ApiResponse<T>
  } catch {
    if (!resp.ok) {
      throw new ApiError(text || `请求失败 (${resp.status})`, resp.status, resp.status)
    }
    throw new ApiError('服务端返回了非 JSON 响应', 50000, resp.status)
  }

  if (!resp.ok || parsed.code !== 0) {
    throw new ApiError(parsed.message || `请求失败 (${resp.status})`, parsed.code ?? resp.status, resp.status)
  }
  return parsed.data
}

export interface SSEHandlers<TResult = unknown> {
  onDelta?: (content: string) => void
  onResult?: (result: TResult) => void
  onDone?: (meta: Record<string, unknown>) => void
  onError?: (err: ApiError) => void
}

async function streamSSE<TResult = unknown>(
  url: string,
  payload: unknown,
  handlers: SSEHandlers<TResult>,
  signal?: AbortSignal,
): Promise<void> {
  const hadToken = Boolean(getToken())
  const headers = buildHeaders({
    'Content-Type': 'application/json',
    Accept: 'text/event-stream',
  })

  const resp = await fetch(url, {
    method: 'POST',
    headers,
    body: JSON.stringify(payload),
    signal,
  })
  if (resp.status === 401 && hadToken) {
    setToken('')
  }

  const contentType = resp.headers.get('Content-Type') || ''
  if (!resp.ok || !contentType.includes('text/event-stream')) {
    const text = await resp.text()
    try {
      const errJson = JSON.parse(text) as ApiResponse<unknown>
      throw new ApiError(errJson.message || `请求失败 (${resp.status})`, errJson.code ?? resp.status, resp.status)
    } catch (e) {
      if (e instanceof ApiError) throw e
      throw new ApiError(text || `请求失败 (${resp.status})`, resp.status, resp.status)
    }
  }

  const reader = resp.body?.getReader()
  if (!reader) {
    throw new ApiError('浏览器不支持流式响应读取', 50000, resp.status)
  }

  const decoder = new TextDecoder('utf-8')
  let buffer = ''

  const dispatchEvent = (block: string) => {
    const lines = block.split(/\r?\n/)
    let eventName = 'message'
    const dataLines: string[] = []
    for (const line of lines) {
      if (line.startsWith('event:')) {
        eventName = line.slice(6).trim()
      } else if (line.startsWith('data:')) {
        dataLines.push(line.slice(5).trim())
      }
    }
    const rawData = dataLines.join('\n')
    if (!rawData) return

    let parsed: Record<string, unknown> | null = null
    try {
      parsed = JSON.parse(rawData) as Record<string, unknown>
    } catch {
      return
    }

    if (eventName === 'delta') {
      const content = typeof parsed.content === 'string' ? parsed.content : ''
      if (content) handlers.onDelta?.(content)
    } else if (eventName === 'result') {
      handlers.onResult?.(parsed as unknown as TResult)
    } else if (eventName === 'done') {
      handlers.onDone?.(parsed)
    } else if (eventName === 'error') {
      const msg = typeof parsed.message === 'string' ? parsed.message : '流式生成发生错误'
      const code = typeof parsed.code === 'number' ? parsed.code : 50200
      const apiErr = new ApiError(msg, code, 502)
      handlers.onError?.(apiErr)
      throw apiErr
    }
  }

  while (true) {
    const { done, value } = await reader.read()
    if (done) break
    buffer += decoder.decode(value, { stream: true })
    const blocks = buffer.split(/\r?\n\r?\n/)
    buffer = blocks.pop() ?? ''
    for (const blk of blocks) {
      if (blk.trim()) dispatchEvent(blk)
    }
  }
  if (buffer.trim()) {
    dispatchEvent(buffer)
  }
}

// 缓存认证后的图片 Blob URL，避免重复请求
const imageBlobCache = new Map<string, string>()

export async function fetchAuthImageUrl(fileId: string): Promise<string> {
  if (imageBlobCache.has(fileId)) {
    return imageBlobCache.get(fileId)!
  }
  const resp = await fetch(`/api/v1/files/${encodeURIComponent(fileId)}`, {
    headers: buildHeaders(),
  })
  if (!resp.ok) {
    throw new ApiError('图片加载失败', resp.status, resp.status)
  }
  const blob = await resp.blob()
  const objectUrl = URL.createObjectURL(blob)
  imageBlobCache.set(fileId, objectUrl)
  return objectUrl
}

export const api = {
  getHealth: () => apiFetch<HealthStatus>('/healthz'),
  getCatalog: () => apiFetch<AssetCatalog>('/api/v1/assets/catalog'),
  getModels: () => apiFetch<ModelCatalog>('/api/v1/models'),
  getActiveSeason: () => apiFetch<SeasonProfile>('/api/v1/season/active'),
  getGuestQuota: () => apiFetch<GuestQuotaStatus>('/api/v1/guest/quota'),
  listSeasons: () => apiFetch<{ items: SeasonProfile[] }>('/api/v1/admin/seasons'),
  saveSeason: (
    version: string,
    payload: Omit<SeasonProfile, 'version' | 'is_active' | 'updated_at'> & { activate?: boolean },
  ) =>
    apiFetch<SeasonProfile>(`/api/v1/admin/seasons/${encodeURIComponent(version)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  activateSeason: (version: string) =>
    apiFetch<SeasonProfile>(`/api/v1/admin/seasons/${encodeURIComponent(version)}/activate`, {
      method: 'POST',
      body: '{}',
    }),

  // Auth
  login: (username: string, password: string) =>
    apiFetch<AuthResult>('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  register: (username: string, password: string, nickname: string) =>
    apiFetch<AuthResult>('/api/v1/auth/register', {
      method: 'POST',
      body: JSON.stringify({ username, password, nickname }),
    }),
  getMe: () => apiFetch<User>('/api/v1/auth/me'),

  // Files
  uploadImage: (file: File) => {
    const form = new FormData()
    form.append('file', file)
    return apiFetch<Attachment>('/api/v1/files/upload', {
      method: 'POST',
      body: form,
    })
  },

  // Conversations
  listConversations: (limit = 40, offset = 0) =>
    apiFetch<{ items: Conversation[]; total: number; max_conversations?: number }>(
      `/api/v1/conversations?limit=${limit}&offset=${offset}`,
    ),
  createConversation: (body: {
    title?: string
    scene?: string
    champion?: string
    band?: string
    enemy_comp?: string
  }) =>
    apiFetch<Conversation>('/api/v1/conversations', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  renameConversation: (id: string, title: string) =>
    apiFetch<{ id: string; title: string }>(`/api/v1/conversations/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify({ title }),
    }),
  deleteConversation: (id: string) =>
    apiFetch<{ deleted: boolean }>(`/api/v1/conversations/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  listMessages: (convId: string) =>
    apiFetch<{ items: Message[] }>(`/api/v1/conversations/${encodeURIComponent(convId)}/messages`),
  streamChatMessage: (
    convId: string,
    payload: { content: string; image_ids?: string[]; model?: string; stream: boolean },
    handlers: SSEHandlers,
    signal?: AbortSignal,
  ) =>
    streamSSE(
      `/api/v1/conversations/${encodeURIComponent(convId)}/messages`,
      payload,
      handlers,
      signal,
    ),

  // Guides
  streamChampionGuide: (
    payload: {
      conversation_id?: string
      champion: string
      band?: string
      enemy_comp?: string
      stream: boolean
    },
    handlers: SSEHandlers<ChampionGuideOutput>,
    signal?: AbortSignal,
  ) => streamSSE<ChampionGuideOutput>('/api/v1/guides/champion', payload, handlers, signal),

  streamAugmentPick: (
    payload: {
      conversation_id?: string
      champion?: string
      tier?: string
      options?: string[]
      image_ids?: string[]
      current_augments?: string[]
      current_items?: string[]
      band?: string
      enemy_comp?: string
      stream: boolean
    },
    handlers: SSEHandlers<AugmentPickOutput>,
    signal?: AbortSignal,
  ) => streamSSE<AugmentPickOutput>('/api/v1/guides/augment-pick', payload, handlers, signal),

  // Knowledge Base
  listKnowledgeDocs: () => apiFetch<{ items: KnowledgeDocument[] }>('/api/v1/knowledge/documents'),
  ingestKnowledgeDoc: (payload: {
    title: string
    content: string
    visibility: 'public' | 'private'
    source?: string
  }) =>
    apiFetch<KnowledgeDocument>('/api/v1/knowledge/documents', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteKnowledgeDoc: (id: string) =>
    apiFetch<{ deleted: boolean }>(`/api/v1/knowledge/documents/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  searchKnowledge: (query: string, topK = 5) =>
    apiFetch<{ items: RetrievedChunk[] }>('/api/v1/knowledge/search', {
      method: 'POST',
      body: JSON.stringify({ query, top_k: topK }),
    }),
  syncPatch: () =>
    apiFetch<PatchSyncResult>('/api/v1/knowledge/sync-patch', {
      method: 'POST',
      body: '{}',
    }),
}
