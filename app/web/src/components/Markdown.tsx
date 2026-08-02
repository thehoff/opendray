import { useEffect, useMemo, useState } from 'react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { Loader2 } from 'lucide-react'

import { cn } from '@/lib/utils'

// Shared markdown renderer — explicit element styling (Knowledge.tsx
// convention, no typography plugin) plus ```mermaid fences rendered as
// SVG diagrams. Used by the file preview dialog and round-table chat.
const MD = {
  h1: (p: any) => <h1 className="mt-4 mb-2 text-lg font-semibold" {...p} />,
  h2: (p: any) => (
    <h2
      className="mt-4 mb-1.5 text-base font-semibold border-b border-border pb-1"
      {...p}
    />
  ),
  h3: (p: any) => <h3 className="mt-3 mb-1 text-sm font-semibold" {...p} />,
  h4: (p: any) => <h4 className="mt-2 mb-1 text-[13px] font-semibold" {...p} />,
  p: (p: any) => <p className="my-1.5 text-sm leading-relaxed" {...p} />,
  ul: (p: any) => (
    <ul className="my-1.5 ml-5 list-disc space-y-0.5 text-sm" {...p} />
  ),
  ol: (p: any) => (
    <ol className="my-1.5 ml-5 list-decimal space-y-0.5 text-sm" {...p} />
  ),
  li: (p: any) => <li className="leading-relaxed" {...p} />,
  strong: (p: any) => <strong className="font-semibold" {...p} />,
  a: (p: any) => (
    <a
      className="text-primary underline"
      target="_blank"
      rel="noreferrer"
      {...p}
    />
  ),
  hr: () => <hr className="my-3 border-border" />,
  blockquote: (p: any) => (
    <blockquote
      className="my-2 border-l-2 border-border pl-3 text-sm text-muted-foreground"
      {...p}
    />
  ),
  table: (p: any) => (
    <div className="my-2 overflow-x-auto">
      <table className="text-sm border-collapse" {...p} />
    </div>
  ),
  th: (p: any) => (
    <th
      className="border border-border bg-muted/50 px-2 py-1 text-left font-semibold"
      {...p}
    />
  ),
  td: (p: any) => <td className="border border-border px-2 py-1" {...p} />,
  // react-markdown wraps block code in its own <pre>; render children
  // directly so the `code` component below fully owns block layout
  // (and mermaid blocks aren't trapped inside a <pre>).
  pre: (p: any) => <>{p.children}</>,
  code: ({ className, children }: any) => {
    const text = String(children ?? '').replace(/\n$/, '')
    if (/language-mermaid/.test(className || '')) {
      return <MermaidBlock chart={text} />
    }
    const isBlock = /language-/.test(className || '') || text.includes('\n')
    if (isBlock) {
      return (
        <pre className="my-2 rounded-md border border-border/50 bg-muted/60 p-3 overflow-x-auto">
          <code className="text-[12px] font-mono">{text}</code>
        </pre>
      )
    }
    return (
      <code className="rounded bg-muted px-1 py-0.5 text-[12px] font-mono">
        {text}
      </code>
    )
  },
}

export function Markdown({
  text,
  stripFrontmatter = false,
  className,
}: {
  text: string
  stripFrontmatter?: boolean
  className?: string
}) {
  // Leading YAML frontmatter is site-generator metadata — noise in a
  // rendered preview. Opt-in because chat messages never carry it.
  const body = useMemo(
    () =>
      stripFrontmatter ? text.replace(/^---\n[\s\S]*?\n---\n/, '') : text,
    [text, stripFrontmatter],
  )
  return (
    <div className={cn(className)}>
      <ReactMarkdown remarkPlugins={[remarkGfm]} components={MD}>
        {body}
      </ReactMarkdown>
    </div>
  )
}

let mermaidSeq = 0

// MermaidBlock lazily imports mermaid (~500 KiB — kept off the entry
// chunk) the first time a ```mermaid fence is actually rendered, and
// swaps the fence for the generated SVG. Render errors fall back to
// showing the fence source with the parser message rather than a
// broken view.
export function MermaidBlock({ chart }: { chart: string }) {
  const [svg, setSvg] = useState<string | null>(null)
  const [err, setErr] = useState<string | null>(null)

  useEffect(() => {
    let cancelled = false
    setSvg(null)
    setErr(null)
    import('mermaid')
      .then(async (mod) => {
        const mermaid = mod.default
        mermaid.initialize({
          startOnLoad: false,
          securityLevel: 'strict',
          theme: document.documentElement.classList.contains('dark')
            ? 'dark'
            : 'default',
        })
        const { svg } = await mermaid.render(`mmd-shared-${mermaidSeq++}`, chart)
        if (!cancelled) setSvg(svg)
      })
      .catch((e) => {
        if (!cancelled) setErr((e as Error).message)
      })
    return () => {
      cancelled = true
    }
  }, [chart])

  if (err) {
    return (
      <div className="my-2 rounded-md border border-state-failed/40 bg-muted/40 p-3">
        <div className="text-[11px] text-state-failed mb-1.5">
          mermaid: {err}
        </div>
        <pre className="text-[12px] font-mono overflow-x-auto">{chart}</pre>
      </div>
    )
  }
  if (!svg) {
    return (
      <div className="my-2 flex items-center gap-2 rounded-md border border-border/50 bg-muted/40 p-3 text-[11px] text-muted-foreground">
        <Loader2 className="size-3 animate-spin" />
        Rendering diagram…
      </div>
    )
  }
  return (
    <div
      className="my-2 flex justify-center overflow-x-auto [&_svg]:max-w-full"
      dangerouslySetInnerHTML={{ __html: svg }}
    />
  )
}
