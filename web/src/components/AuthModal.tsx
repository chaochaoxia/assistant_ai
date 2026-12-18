import React, { useEffect, useState } from 'react'
import { AlertCircle, KeyRound, Loader2, ShieldCheck, Sparkles, X } from 'lucide-react'
import { api, setToken } from '../lib/api'
import type { User } from '../types/api'

export function AuthModal({
  open,
  canClose,
  promptMessage,
  onClose,
  onSuccess,
}: {
  open: boolean
  canClose: boolean
  promptMessage?: string
  onClose: () => void
  onSuccess: (user: User) => void
}) {
  const [mode, setMode] = useState<'login' | 'register'>('login')
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [nickname, setNickname] = useState('')
  const [loading, setLoading] = useState(false)
  const [errorMsg, setErrorMsg] = useState('')

  useEffect(() => {
    if (open) {
      setErrorMsg('')
    }
  }, [open, promptMessage])

  if (!open) return null

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!username.trim() || !password) return
    setLoading(true)
    setErrorMsg('')
    try {
      const res =
        mode === 'login'
          ? await api.login(username.trim(), password)
          : await api.register(username.trim(), password, nickname.trim())
      setToken(res.token)
      onSuccess(res.user)
      onClose()
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '认证失败')
    } finally {
      setLoading(false)
    }
  }

  return (
    <div
      onClick={() => {
        if (canClose) onClose()
      }}
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4 backdrop-blur-sm"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="hex-card max-h-[90dvh] w-full max-w-md overflow-y-auto rounded-2xl p-5 shadow-2xl sm:p-6"
      >
        <div className="mb-5 flex items-center justify-between">
          <div className="flex items-center gap-2.5">
            <div className="flex h-10 w-10 items-center justify-center rounded-xl border border-[#c8aa6e]/40 bg-[#0ac8b9]/15 text-[#0ac8b9]">
              <ShieldCheck className="h-5 w-5" />
            </div>
            <div>
              <h3 className="text-base font-bold text-[#f0e6d2]">
                {mode === 'login' ? '登录海克斯大乱斗助手' : '注册召唤师账号'}
              </h3>
              <p className="text-xs text-slate-400">多用户历史会话与私有笔记强隔离</p>
            </div>
          </div>
          {canClose && (
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg p-1 text-slate-400 hover:bg-white/10 hover:text-white"
            >
              <X className="h-5 w-5" />
            </button>
          )}
        </div>

        <div className="mb-4 grid grid-cols-2 gap-1 rounded-xl border border-white/10 bg-[#081120] p-1 text-xs font-semibold">
          <button
            type="button"
            onClick={() => {
              setMode('login')
              setErrorMsg('')
            }}
            className={`rounded-lg py-2 transition ${
              mode === 'login' ? 'bg-[#12243f] text-[#f0e6d2]' : 'text-slate-400 hover:text-white'
            }`}
          >
            登录
          </button>
          <button
            type="button"
            onClick={() => {
              setMode('register')
              setErrorMsg('')
            }}
            className={`rounded-lg py-2 transition ${
              mode === 'register'
                ? 'bg-[#12243f] text-[#f0e6d2]'
                : 'text-slate-400 hover:text-white'
            }`}
          >
            注册
          </button>
        </div>

        {promptMessage && (
          <div className="mb-3 flex items-start gap-2 rounded-xl border border-[#c8aa6e]/45 bg-[#c8aa6e]/12 px-3 py-2.5 text-xs leading-relaxed text-[#f0d89d]">
            <Sparkles className="mt-0.5 h-4 w-4 shrink-0 text-[#e6c989]" />
            <span>{promptMessage}</span>
          </div>
        )}

        {errorMsg && (
          <div className="mb-3 flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-950/40 px-3 py-2 text-xs text-rose-200">
            <AlertCircle className="h-4 w-4 shrink-0 text-rose-400" />
            <span>{errorMsg}</span>
          </div>
        )}

        <form onSubmit={handleSubmit} className="space-y-3">
          <div>
            <label className="mb-1 block text-xs text-[#c8aa6e]">用户名</label>
            <input
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              required
              minLength={3}
              placeholder="至少 3 个字符"
              className="w-full rounded-xl border border-white/10 bg-[#081222] px-3.5 py-2.5 text-sm text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
            />
          </div>

          {mode === 'register' && (
            <div>
              <label className="mb-1 block text-xs text-[#c8aa6e]">昵称（可选）</label>
              <input
                value={nickname}
                onChange={(e) => setNickname(e.target.value)}
                placeholder="例如：峡谷卡莎王"
                className="w-full rounded-xl border border-white/10 bg-[#081222] px-3.5 py-2.5 text-sm text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
              />
            </div>
          )}

          <div>
            <label className="mb-1 block text-xs text-[#c8aa6e]">密码</label>
            <input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
              minLength={6}
              placeholder="至少 6 位"
              className="w-full rounded-xl border border-white/10 bg-[#081222] px-3.5 py-2.5 text-sm text-[#f0e6d2] outline-none focus:border-[#0ac8b9]"
            />
          </div>

          <button
            type="submit"
            disabled={loading}
            className="mt-2 flex w-full items-center justify-center gap-2 rounded-xl bg-gradient-to-r from-[#0ac8b9] to-[#0891b2] py-2.5 text-sm font-bold text-[#04101c] transition hover:brightness-110 disabled:opacity-50"
          >
            {loading ? <Loader2 className="h-4 w-4 animate-spin" /> : <KeyRound className="h-4 w-4" />}
            {mode === 'login' ? '立即登录' : '注册并进入'}
          </button>
        </form>
      </div>
    </div>
  )
}
