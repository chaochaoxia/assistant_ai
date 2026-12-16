import React, { useCallback, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'

/**
 * 基于 fixed + Portal(document.body) 的防裁切提示框（同时兼容桌面端悬停与手机/平板触屏点击）：
 * - 永远不被父级 overflow-y-auto / 表格 / 侧边栏截断；
 * - 自动按视口左右上下边界防溢出（贴近顶部时自动翻转到下方显示）；
 * - 手机/触屏点击即可展开，再次点击或滚动/点空白处自动收起。
 */
export function HoverTooltip({
  children,
  content,
  width = 272,
  inline = true,
}: {
  children: React.ReactNode
  content: React.ReactNode
  width?: number
  inline?: boolean
}) {
  const triggerRef = useRef<HTMLSpanElement | null>(null)
  const [pos, setPos] = useState<{ left: number; top: number; below: boolean } | null>(null)
  const [pinned, setPinned] = useState(false)

  const computePos = useCallback(() => {
    const el = triggerRef.current
    if (!el) return null
    const rect = el.getBoundingClientRect()
    const pad = 12
    const maxW = Math.min(width, window.innerWidth - pad * 2)
    let left = rect.left + rect.width / 2 - maxW / 2
    if (left < pad) left = pad
    if (left + maxW > window.innerWidth - pad) {
      left = window.innerWidth - pad - maxW
    }
    const below = rect.top < 150
    const top = below ? rect.bottom + 8 : rect.top - 8
    return { left, top, below }
  }, [width])

  const handleEnter = () => {
    const next = computePos()
    if (next) setPos(next)
  }

  const handleLeave = () => {
    if (!pinned) setPos(null)
  }

  const handleClick = (e: React.MouseEvent) => {
    // 触屏设备点击切换显示，方便查看海克斯与装备说明
    if (window.matchMedia('(hover: none)').matches) {
      e.stopPropagation()
      if (pos) {
        setPos(null)
        setPinned(false)
      } else {
        const next = computePos()
        if (next) {
          setPos(next)
          setPinned(true)
        }
      }
    }
  }

  useEffect(() => {
    if (!pinned) return
    const close = () => {
      setPos(null)
      setPinned(false)
    }
    window.addEventListener('click', close)
    window.addEventListener('scroll', close, true)
    return () => {
      window.removeEventListener('click', close)
      window.removeEventListener('scroll', close, true)
    }
  }, [pinned])

  return (
    <span
      ref={triggerRef}
      onMouseEnter={handleEnter}
      onMouseLeave={handleLeave}
      onClick={handleClick}
      className={inline ? 'inline-flex align-middle' : 'block'}
    >
      {children}
      {pos &&
        createPortal(
          <div
            style={{
              position: 'fixed',
              left: `${pos.left}px`,
              top: `${pos.top}px`,
              width: `${Math.min(width, window.innerWidth - 24)}px`,
              transform: pos.below ? 'translateY(0)' : 'translateY(-100%)',
              zIndex: 9999,
            }}
            className="pointer-events-none rounded-xl border border-[#c8aa6e]/45 bg-[#070f1d]/98 p-2.5 text-left text-xs leading-relaxed text-[#e2e8f0] shadow-2xl backdrop-blur-md"
          >
            {content}
          </div>,
          document.body,
        )}
    </span>
  )
}
