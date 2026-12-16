import React, { useMemo } from 'react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import type { CatalogIndex } from '../lib/catalog'
import { InlineEntityPill } from './EntityBadge'

function transformChildren(children: React.ReactNode, catalog: CatalogIndex): React.ReactNode {
  return React.Children.map(children, (child, idx) => {
    if (typeof child === 'string') {
      const segments = catalog.segmentText(child)
      if (segments.length === 1 && segments[0].type === 'text') {
        return child
      }
      return segments.map((seg, sIdx) => {
        const key = `${idx}-${sIdx}`
        if (seg.type === 'text') return <React.Fragment key={key}>{seg.value}</React.Fragment>
        if (seg.type === 'augment') {
          return <InlineEntityPill key={key} kind="augment" label={seg.label} augment={seg.asset} />
        }
        if (seg.type === 'item') {
          return <InlineEntityPill key={key} kind="item" label={seg.label} item={seg.asset} />
        }
        return <InlineEntityPill key={key} kind="champion" label={seg.label} champion={seg.asset} />
      })
    }
    if (React.isValidElement<{ children?: React.ReactNode }>(child) && child.props?.children) {
      // 不破坏代码块内部文本
      if (child.type === 'code' || child.type === 'pre') {
        return child
      }
      return React.cloneElement(child, {
        ...child.props,
        children: transformChildren(child.props.children, catalog),
      })
    }
    return child
  })
}

export function RichMarkdown({
  content,
  catalog,
}: {
  content: string
  catalog: CatalogIndex
}) {
  const components = useMemo(
    () => ({
      p: ({ children }: { children?: React.ReactNode }) => (
        <p>{transformChildren(children, catalog)}</p>
      ),
      li: ({ children }: { children?: React.ReactNode }) => (
        <li>{transformChildren(children, catalog)}</li>
      ),
      td: ({ children }: { children?: React.ReactNode }) => (
        <td>{transformChildren(children, catalog)}</td>
      ),
      table: ({ children }: { children?: React.ReactNode }) => (
        <div className="my-2 overflow-x-auto">
          <table>{children}</table>
        </div>
      ),
      blockquote: ({ children }: { children?: React.ReactNode }) => (
        <blockquote>{transformChildren(children, catalog)}</blockquote>
      ),
    }),
    [catalog],
  )

  return (
    <div className="hex-prose break-words">
      <ReactMarkdown remarkPlugins={[remarkGfm]} components={components}>
        {content}
      </ReactMarkdown>
    </div>
  )
}
