import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { FolderOpen, Loader2, Rocket } from 'lucide-react'
import { toast } from 'sonner'

import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { FileBrowserDialog } from '@/components/sessions/FileBrowserDialog'
import { getHomeDir } from '@/lib/fs'
import {
  fetchExportMarkdown,
  kickoffProject,
  listKickoffOptions,
  type RoundTable,
} from '@/lib/roundtable'

interface Props {
  rt: RoundTable
  // Pre-filled framing document (latest summary, else the full export).
  framingPrefill: string
  open: boolean
  onClose: () => void
  // Fired after the project exists and the table is rebound.
  onDone: (cwd: string) => void
}

// KickoffDialog turns the discussion into a ready-to-work project: a
// folder (created by the operator's configured bootstrap command, or a
// plain mkdir + git init), the framing written into docs/roundtables/
// + an AGENTS.md stub, and the table's cwd rebound so this round table
// becomes the project's standing council.
export function KickoffDialog({
  rt,
  framingPrefill,
  open,
  onClose,
  onDone,
}: Props) {
  const qc = useQueryClient()
  const [parentDir, setParentDir] = useState('')
  const [name, setName] = useState('')
  const [framingDoc, setFramingDoc] = useState('')
  // Named scaffold option ('' = plain mkdir + git init). Options come
  // from operator config; the UI only ever sees the names.
  const [bootstrap, setBootstrap] = useState('')
  const [browserOpen, setBrowserOpen] = useState(false)

  const optionsQuery = useQuery({
    queryKey: ['round-table-kickoff-options'],
    queryFn: listKickoffOptions,
    enabled: open,
    staleTime: 60_000,
  })

  // Seed defaults per open: parent from the current project's parent
  // (or $HOME), framing from the prefill. Name stays operator-typed.
  useEffect(() => {
    if (!open) return
    setFramingDoc(framingPrefill)
    // No summary to prefill from → fall back to the full server-rendered
    // export (the canonical renderer) so the framing is never empty.
    if (!framingPrefill.trim()) {
      fetchExportMarkdown(rt.id)
        .then(({ content }) => {
          setFramingDoc((cur) => (cur.trim() ? cur : content))
        })
        .catch(() => {})
    }
    if (rt.cwd) {
      setParentDir(rt.cwd.replace(/\/[^/]+\/?$/, '') || rt.cwd)
    } else {
      getHomeDir()
        .then((h) => setParentDir((cur) => cur || h))
        .catch(() => {})
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  const kickoff = useMutation({
    mutationFn: () =>
      kickoffProject(rt.id, {
        parent_dir: parentDir.trim(),
        name: name.trim(),
        framing_doc: framingDoc,
        bootstrap,
      }),
    onSuccess: (res) => {
      qc.invalidateQueries({ queryKey: ['round-table', rt.id] })
      qc.invalidateQueries({ queryKey: ['round-tables'] })
      toast.success(`Project ready at ${res.cwd}`, {
        description: res.bootstrap_used
          ? `bootstrap ran · framing in ${res.kickoff_doc}`
          : `git init · framing in ${res.kickoff_doc}`,
      })
      onDone(res.cwd)
    },
    onError: (e: Error) => toast.error('Kickoff failed', { description: e.message }),
  })

  const canSubmit =
    parentDir.trim().startsWith('/') &&
    /^[a-zA-Z0-9][a-zA-Z0-9._-]*$/.test(name.trim()) &&
    !kickoff.isPending

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose()
      }}
    >
      <DialogContent className="max-w-lg">
        <DialogTitle>Kick off project</DialogTitle>
        <p className="text-xs text-muted-foreground -mt-1">
          Creates the project folder, writes this discussion in as framing,
          and rebinds this round table as the project&apos;s standing council.
        </p>

        <div className="flex flex-col gap-4 mt-2">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ko-parent">Parent directory</Label>
            <div className="flex gap-1.5">
              <Input
                id="ko-parent"
                value={parentDir}
                onChange={(e) => setParentDir(e.target.value)}
                placeholder="/home/you/code"
              />
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="shrink-0"
                onClick={() => setBrowserOpen(true)}
              >
                <FolderOpen className="size-3.5" />
              </Button>
            </div>
          </div>

          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ko-name">Project name</Label>
            <Input
              id="ko-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="my-new-project"
            />
          </div>

          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ko-framing">Framing document</Label>
            <textarea
              id="ko-framing"
              value={framingDoc}
              onChange={(e) => setFramingDoc(e.target.value)}
              rows={8}
              className="rounded-md border border-border bg-background p-2 text-[12px] font-mono leading-relaxed resize-y"
            />
            <span className="text-[11px] text-muted-foreground">
              Written to docs/roundtables/ in the new project; AGENTS.md
              points future agent sessions at it.
            </span>
          </div>

          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ko-bootstrap">Project scaffold</Label>
            <select
              id="ko-bootstrap"
              value={bootstrap}
              onChange={(e) => setBootstrap(e.target.value)}
              className="h-8 rounded-md border border-border bg-background px-2 text-[12px]"
            >
              <option value="">None — mkdir + git init</option>
              {(optionsQuery.data ?? []).map((n) => (
                <option key={n} value={n}>
                  {n}
                </option>
              ))}
            </select>
            <span className="text-[11px] text-muted-foreground">
              Named scaffold commands are configured on the gateway
              ([[roundtable.bootstrap]] in config.toml); the browser only
              picks by name.
            </span>
          </div>

          <div className="flex justify-end gap-2">
            <Button type="button" variant="ghost" size="sm" onClick={onClose}>
              Cancel
            </Button>
            <Button
              type="button"
              variant="accent"
              size="sm"
              disabled={!canSubmit}
              onClick={() => kickoff.mutate()}
            >
              {kickoff.isPending ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <Rocket className="size-3.5" />
              )}
              Kick off
            </Button>
          </div>
        </div>

        <FileBrowserDialog
          open={browserOpen}
          onOpenChange={setBrowserOpen}
          initialPath={parentDir.trim() || undefined}
          onSelect={(p) => setParentDir(p)}
        />
      </DialogContent>
    </Dialog>
  )
}
