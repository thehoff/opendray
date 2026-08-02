import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { BookmarkPlus, FolderOpen, Trash2 } from 'lucide-react'

import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { FileBrowserDialog } from '@/components/sessions/FileBrowserDialog'
import {
  createRoundTable,
  createRoundTableProfile,
  deleteRoundTableProfile,
  listRoundTableProfiles,
  listSeatModels,
  SEAT_MODEL_DEFAULT,
  SEAT_PROVIDERS,
  SEAT_SUPPORTS_ACCOUNT,
  type RoundTable,
  type RoundTableProfile,
  type SeatProvider,
} from '@/lib/roundtable'
import { listClaudeAccounts } from '@/lib/claudeAccounts'
import { listAntigravityAccounts } from '@/lib/antigravityAccounts'
import { SeatPicker, emptySeat, type SeatDraft } from './SeatPicker'
import { type AccountOption } from './seatPickerHelpers'

interface Props {
  open: boolean
  onClose: () => void
  onCreated: (rt: RoundTable) => void
}

// Seat the three vendors that work out of the box by default. grok and
// opencode are offered as toggles (see SEAT_PROVIDERS) but off initially —
// grok needs the CLI installed + `grok login` on the gateway host, and
// opencode needs its own provider auth, so defaulting them on would create
// failing seats before they're configured.
const DEFAULT_SEATS: SeatDraft[] = [
  emptySeat('claude'),
  { ...emptySeat('codex'), model: SEAT_MODEL_DEFAULT.codex ?? '' },
  emptySeat('antigravity'),
]

export function CreateRoundTableDialog({ open, onClose, onCreated }: Props) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  // Member rows — provider + optional display NAME (multiple rows may
  // share a provider when named: the council-of-personas case) + model /
  // account / persona.
  const [rows, setRows] = useState<SeatDraft[]>(DEFAULT_SEATS)
  const [cwd, setCwd] = useState('')
  const [framing, setFraming] = useState('')
  const [browserOpen, setBrowserOpen] = useState(false)
  const [profileId, setProfileId] = useState('')

  // Saved panel configurations — picking one pre-fills seats / models /
  // personas / framing so recurring panels are one click, not a form.
  const profilesQuery = useQuery({
    queryKey: ['round-table-profiles'],
    queryFn: listRoundTableProfiles,
    enabled: open,
  })

  const applyProfile = (p: RoundTableProfile) => {
    setProfileId(p.id)
    setRows(
      p.seats
        .filter((s): s is typeof s & { provider: SeatProvider } =>
          (SEAT_PROVIDERS as readonly string[]).includes(s.provider),
        )
        .map((s) => ({
          provider: s.provider,
          name: s.name ?? '',
          model: s.model ?? '',
          account_id: s.account_id ?? '',
          persona: s.persona ?? '',
        })),
    )
    setFraming(p.framing ?? '')
  }

  const rowsToSeats = () =>
    rows.map((r) => ({
      provider: r.provider,
      name: r.name.trim() || undefined,
      model: r.model.trim() || undefined,
      account_id: SEAT_SUPPORTS_ACCOUNT.has(r.provider)
        ? r.account_id.trim() || undefined
        : undefined,
      persona: r.persona.trim() || undefined,
    }))

  const saveProfile = useMutation({
    mutationFn: () => {
      const name = window.prompt('Profile name (e.g. "council review")')
      if (!name?.trim()) return Promise.reject(new Error('cancelled'))
      return createRoundTableProfile({
        name: name.trim(),
        framing: framing.trim() || undefined,
        seats: rowsToSeats(),
      })
    },
    onSuccess: (p) => {
      setProfileId(p.id)
      qc.invalidateQueries({ queryKey: ['round-table-profiles'] })
      toast.success(`Profile "${p.name}" saved`)
    },
    onError: (e: Error) => {
      if (e.message !== 'cancelled') toast.error(e.message)
    },
  })

  const removeProfile = useMutation({
    mutationFn: (id: string) => deleteRoundTableProfile(id),
    onSuccess: () => {
      setProfileId('')
      qc.invalidateQueries({ queryKey: ['round-table-profiles'] })
    },
    onError: (e: Error) => toast.error(e.message),
  })

  // Selectable models per provider (antigravity enumerated live from the CLI).
  const modelsQuery = useQuery({
    queryKey: ['round-table-models'],
    queryFn: listSeatModels,
    staleTime: 60_000,
    enabled: open,
  })

  // Multi-account sources — claude (config dir + OAuth) and antigravity
  // (dedicated HOME). Only enabled accounts can be pinned to a seat.
  const claudeAccountsQuery = useQuery({
    queryKey: ['claude-accounts'],
    queryFn: listClaudeAccounts,
    enabled: open,
  })
  const agyAccountsQuery = useQuery({
    queryKey: ['antigravity-accounts'],
    queryFn: listAntigravityAccounts,
    enabled: open,
  })
  const accountsFor = (p: SeatProvider): AccountOption[] => {
    const raw =
      p === 'claude'
        ? claudeAccountsQuery.data
        : p === 'antigravity'
          ? agyAccountsQuery.data
          : undefined
    return (raw ?? [])
      .filter((a) => a.enabled)
      .map((a) => ({
        id: a.id,
        label: a.display_name || a.name,
        usable: a.token_filled,
      }))
  }

  // Auto-pick a concrete account for rows on multi-account providers
  // (2+ accounts → "default" is ambiguous, force a concrete choice).
  useEffect(() => {
    if (!open) return
    setRows((cur) =>
      cur.map((r) => {
        if (r.account_id || !SEAT_SUPPORTS_ACCOUNT.has(r.provider)) return r
        const accts = accountsFor(r.provider)
        if (accts.length >= 2) {
          return { ...r, account_id: accts[0].id }
        }
        return r
      }),
    )
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, claudeAccountsQuery.data, agyAccountsQuery.data])

  const reset = () => {
    setRows(DEFAULT_SEATS)
    setCwd('')
    setFraming('')
  }

  const create = useMutation({
    mutationFn: () =>
      createRoundTable({
        // No topic — the chat names itself from the first message.
        cwd: cwd.trim() || undefined,
        framing: framing.trim() || undefined,
        seats: rowsToSeats(),
      }),
    onSuccess: (rt) => {
      qc.invalidateQueries({ queryKey: ['round-tables'] })
      reset()
      onCreated(rt)
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const canSubmit = rows.length >= 1

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose()
      }}
    >
      <DialogContent className="max-w-lg">
        <DialogTitle>{t('web.roundTable.dialog.title')}</DialogTitle>
        <p className="text-xs text-muted-foreground -mt-1">
          {t('web.roundTable.dialog.description')}
        </p>

        <div className="flex flex-col gap-4 mt-2">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="rt-profile">Profile</Label>
            <div className="flex items-center gap-1.5">
              <select
                id="rt-profile"
                value={profileId}
                onChange={(e) => {
                  const p = (profilesQuery.data ?? []).find(
                    (x) => x.id === e.target.value,
                  )
                  if (p) applyProfile(p)
                  else setProfileId('')
                }}
                className="flex-1 h-8 rounded-md border border-border bg-background px-2 text-[12px]"
              >
                <option value="">
                  {(profilesQuery.data?.length ?? 0) === 0
                    ? 'No saved profiles yet'
                    : 'Start from a profile…'}
                </option>
                {(profilesQuery.data ?? []).map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name} — {p.seats.map((s) => s.provider).join(', ')}
                  </option>
                ))}
              </select>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                title="Save the current configuration as a profile"
                disabled={rows.length === 0 || saveProfile.isPending}
                onClick={() => saveProfile.mutate()}
              >
                <BookmarkPlus className="size-3.5" />
              </Button>
              {profileId && (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  title="Delete the selected profile"
                  disabled={removeProfile.isPending}
                  onClick={() => {
                    if (window.confirm('Delete this profile?')) {
                      removeProfile.mutate(profileId)
                    }
                  }}
                >
                  <Trash2 className="size-3.5" />
                </Button>
              )}
            </div>
          </div>

          <div className="flex flex-col gap-1.5">
            <Label>{t('web.roundTable.dialog.seats')}</Label>
            <SeatPicker
              rows={rows}
              onChange={setRows}
              modelOptions={modelsQuery.data ?? {}}
              accountsFor={accountsFor}
            />
            <span className="text-[11px] text-muted-foreground">
              {t('web.roundTable.dialog.seatsHint')}
            </span>
          </div>

          <div className="flex flex-col gap-1.5">
            <Label htmlFor="rt-cwd">{t('web.roundTable.dialog.project')}</Label>
            <div className="flex gap-1.5">
              <Input
                id="rt-cwd"
                value={cwd}
                onChange={(e) => setCwd(e.target.value)}
                placeholder={t('web.roundTable.dialog.cwdPlaceholder')}
                className="flex-1 font-mono text-xs"
              />
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => setBrowserOpen(true)}
                className="shrink-0 gap-1"
              >
                <FolderOpen className="size-3.5" />
                {t('web.roundTable.dialog.browse')}
              </Button>
            </div>
            <span className="text-[11px] text-muted-foreground">
              {t('web.roundTable.dialog.cwdHint')}
            </span>
          </div>

          <div className="flex flex-col gap-1.5">
            <Label htmlFor="rt-framing">
              {t('web.roundTable.dialog.framing')}
            </Label>
            <textarea
              id="rt-framing"
              value={framing}
              onChange={(e) => setFraming(e.target.value)}
              placeholder={t('web.roundTable.dialog.framingPlaceholder')}
              rows={2}
              className="w-full resize-none rounded-md border border-border bg-background px-2 py-1.5 text-xs focus:outline-none focus:ring-1 focus:ring-ring"
            />
          </div>
        </div>

        <div className="flex justify-end gap-2 mt-4">
          <Button variant="ghost" size="sm" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button
            size="sm"
            disabled={!canSubmit || create.isPending}
            onClick={() => create.mutate()}
          >
            {t('web.roundTable.dialog.start')}
          </Button>
        </div>

        <FileBrowserDialog
          open={browserOpen}
          onOpenChange={setBrowserOpen}
          initialPath={cwd.trim() || undefined}
          onSelect={(p) => setCwd(p)}
        />
      </DialogContent>
    </Dialog>
  )
}
