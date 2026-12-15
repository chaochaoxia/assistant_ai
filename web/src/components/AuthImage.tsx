import { useEffect, useState } from 'react'
import { Image as ImageIcon, X } from 'lucide-react'
import { ApiError, fetchAuthImageUrl } from '../lib/api'

export function AuthImage({
  fileId,
  alt,
  className = 'h-20 w-28 rounded-lg object-cover',
}: {
  fileId: string
  alt: string
  className?: string
}) {
  const [src, setSrc] = useState<string>('')
  const [errorKind, setErrorKind] = useState<'none' | 'expired' | 'failed'>('none')
  const [zoomed, setZoomed] = useState(false)

  useEffect(() => {
    let active = true
    setErrorKind('none')
    fetchAuthImageUrl(fileId)
      .then((url) => {
        if (active) setSrc(url)
      })
      .catch((err) => {
        if (!active) return
        if (err instanceof ApiError && err.httpStatus === 404) {
          setErrorKind('expired')
        } else {
          setErrorKind('failed')
        }
      })
    return () => {
      active = false
    }
  }, [fileId])

  if (errorKind !== 'none' || !src) {
    return (
      <div className="flex h-20 w-32 items-center justify-center rounded-lg border border-white/10 bg-[#0d192c] px-2 text-center text-[11px] text-slate-400">
        <ImageIcon className="mr-1 h-3.5 w-3.5 shrink-0" />
        {errorKind === 'expired' ? '原图已过期清理' : errorKind === 'failed' ? '加载失败' : '加载中'}
      </div>
    )
  }

  return (
    <>
      <img
        src={src}
        alt={alt}
        onClick={() => setZoomed(true)}
        className={`${className} cursor-zoom-in border border-[#c8aa6e]/35 transition hover:border-[#0ac8b9]`}
      />
      {zoomed && (
        <div
          onClick={() => setZoomed(false)}
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-6 backdrop-blur-sm"
        >
          <button
            type="button"
            onClick={() => setZoomed(false)}
            className="absolute right-6 top-6 rounded-full border border-white/20 bg-slate-900/90 p-2 text-slate-200 hover:border-[#0ac8b9]"
          >
            <X className="h-5 w-5" />
          </button>
          <img
            src={src}
            alt={alt}
            onClick={(e) => e.stopPropagation()}
            className="max-h-[88vh] max-w-[90vw] rounded-xl border border-[#c8aa6e]/40 shadow-2xl"
          />
        </div>
      )}
    </>
  )
}
