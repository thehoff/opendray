import { useTranslation } from 'react-i18next'
import { Plus, X } from 'lucide-react'

import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  SEAT_PROVIDERS,
  SEAT_SUPPORTS_ACCOUNT,
  SEAT_VENDOR,
  type SeatModelOption,
  type SeatProvider,
} from '@/lib/roundtable'
import {
  DEFAULT_ACCOUNT,
  DEFAULT_MODEL,
  PERSONA_PRESET_KEYS,
  type AccountOption,
} from './seatPickerHelpers'

// SeatDraft is one editable member row. name '' = classic
// provider-identified seat; naming rows is what allows several members
// on the same provider (a council of personas all backed by claude).
export interface SeatDraft {
  provider: SeatProvider
  name: string
  model: string
  account_id: string
  persona: string
}

export function emptySeat(provider: SeatProvider): SeatDraft {
  return { provider, name: '', model: '', account_id: '', persona: '' }
}

interface SeatPickerProps {
  rows: SeatDraft[]
  onChange: (rows: SeatDraft[]) => void
  // Selectable models per provider (enumerated live for some CLIs).
  modelOptions: Record<string, SeatModelOption[]>
  // Enabled accounts for a provider (empty for those without multi-account).
  accountsFor: (p: SeatProvider) => AccountOption[]
}

// SeatPicker renders the member list as editable rows: provider, display
// name (optional — enables multiple seats per provider), model, account
// (claude/antigravity) and persona with role presets. Presentational:
// the parent owns the rows so the same picker drives the create dialog
// and the live members editor.
export function SeatPicker({
  rows,
  onChange,
  modelOptions,
  accountsFor,
}: SeatPickerProps) {
  const { t } = useTranslation()

  const patch = (i: number, p: Partial<SeatDraft>) =>
    onChange(rows.map((r, j) => (j === i ? { ...r, ...p } : r)))
  const remove = (i: number) => onChange(rows.filter((_, j) => j !== i))

  return (
    <div className="flex flex-col gap-2">
      {rows.map((row, i) => {
        const options = modelOptions[row.provider] ?? []
        const accts = accountsFor(row.provider)
        const showAccount =
          SEAT_SUPPORTS_ACCOUNT.has(row.provider) && accts.length > 0
        const forcePick = accts.length >= 2
        return (
          <div
            key={i}
            className="flex flex-col gap-1.5 rounded-md border border-border bg-card/40 p-2"
          >
            <div className="flex items-center gap-2">
              <Select
                value={row.provider}
                onValueChange={(v) =>
                  patch(i, { provider: v as SeatProvider, account_id: '', model: '' })
                }
              >
                <SelectTrigger className="h-8 w-36 shrink-0 text-xs capitalize">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {SEAT_PROVIDERS.map((p) => (
                    <SelectItem key={p} value={p} className="capitalize">
                      {p} — {SEAT_VENDOR[p]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Input
                value={row.name}
                onChange={(e) => patch(i, { name: e.target.value })}
                placeholder={`name (optional, e.g. melanie) — @${row.name.trim().toLowerCase() || row.provider}`}
                className="h-8 flex-1 text-xs"
              />
              <Select
                value={row.model === '' ? DEFAULT_MODEL : row.model}
                onValueChange={(v) =>
                  patch(i, { model: v === DEFAULT_MODEL ? '' : v })
                }
              >
                <SelectTrigger className="h-8 w-44 shrink-0 text-xs">
                  <SelectValue
                    placeholder={t('web.roundTable.dialog.modelPlaceholder')}
                  />
                </SelectTrigger>
                <SelectContent>
                  {options.length === 0 && (
                    <SelectItem value={DEFAULT_MODEL}>
                      {t('web.roundTable.dialog.modelLoading')}
                    </SelectItem>
                  )}
                  {options.map((m) => (
                    <SelectItem
                      key={m.value || DEFAULT_MODEL}
                      value={m.value || DEFAULT_MODEL}
                    >
                      {m.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="shrink-0 px-1.5"
                onClick={() => remove(i)}
                title="Remove member"
              >
                <X className="size-3.5" />
              </Button>
            </div>
            {showAccount && (
              <Select
                value={row.account_id === '' ? DEFAULT_ACCOUNT : row.account_id}
                onValueChange={(v) =>
                  patch(i, { account_id: v === DEFAULT_ACCOUNT ? '' : v })
                }
              >
                <SelectTrigger className="h-7 w-64 text-xs">
                  <SelectValue
                    placeholder={t('web.roundTable.dialog.accountPlaceholder')}
                  />
                </SelectTrigger>
                <SelectContent>
                  {!forcePick && (
                    <SelectItem value={DEFAULT_ACCOUNT}>
                      {t('web.roundTable.dialog.accountDefault')}
                    </SelectItem>
                  )}
                  {accts.map((a) => (
                    <SelectItem key={a.id} value={a.id} disabled={!a.usable}>
                      {a.label}
                      {a.usable
                        ? ''
                        : ` (${t('web.roundTable.dialog.accountNoToken')})`}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
            <textarea
              value={row.persona}
              onChange={(e) => patch(i, { persona: e.target.value })}
              placeholder={t('web.roundTable.dialog.personaPlaceholder')}
              rows={2}
              className="w-full resize-none rounded-md border border-border bg-background px-2 py-1 text-xs focus:outline-none focus:ring-1 focus:ring-ring"
            />
            <div className="flex flex-wrap items-center gap-1">
              <span className="text-[10px] text-muted-foreground">
                {t('web.roundTable.dialog.personaPresets.label')}
              </span>
              {PERSONA_PRESET_KEYS.map((key) => {
                const label = t(`web.roundTable.dialog.personaPresets.${key}`)
                return (
                  <button
                    key={key}
                    type="button"
                    onClick={() => patch(i, { persona: label })}
                    className="rounded-full border border-border bg-card px-1.5 py-0.5 text-[10px] text-muted-foreground transition-colors hover:text-foreground"
                  >
                    {label}
                  </button>
                )
              })}
            </div>
          </div>
        )
      })}
      <div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => onChange([...rows, emptySeat('claude')])}
        >
          <Plus className="size-3.5" />
          Add member
        </Button>
      </div>
    </div>
  )
}
