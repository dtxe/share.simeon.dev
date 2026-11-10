import { useEffect, useRef, useState } from 'react'
import { formatCents } from '../lib/split'
import { Button } from '../components/ui/Button'
import { Badge } from '../components/ui/Badge'
import { parseTotalCents } from '../lib/parseTotal'

export function TotalPaidSection({
  subtotalCents,
  totalPaidCents,
  fromReceipt,
  onSave,
}: {
  subtotalCents: number
  totalPaidCents: number | null
  fromReceipt: boolean
  onSave: (cents: number) => Promise<void>
}) {
  const [value, setValue] = useState(() => (totalPaidCents != null ? (totalPaidCents / 100).toFixed(2) : ''))
  const userEdited = useRef(false)
  const lastSaved = useRef(totalPaidCents)
  const savingRef = useRef(false)
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState('')

  useEffect(() => {
    if (!userEdited.current) {
      setValue(totalPaidCents != null ? (totalPaidCents / 100).toFixed(2) : '')
    }
    lastSaved.current = totalPaidCents
  }, [totalPaidCents])

  const parsed = parseTotalCents(value)
  const invalid = value.trim() !== '' && parsed === null
  const delta = parsed != null ? parsed - subtotalCents : 0
  const pct = subtotalCents > 0 ? (delta / subtotalCents) * 100 : 0

  async function persist(cents: number) {
    if (savingRef.current || cents === lastSaved.current) return
    savingRef.current = true
    setSaving(true)
    setSaveError('')
    try { await onSave(cents); lastSaved.current = cents }
    catch { setSaveError('Could not save the total. Your entry is still here. Try again before leaving.') }
    finally { savingRef.current = false; setSaving(false) }
  }
  function commit() {
    if (parsed != null) void persist(parsed)
  }

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center gap-2 rounded-lg border border-border bg-surface px-4 py-3">
        <span className="text-lg">$</span>
        <input
          inputMode="decimal"
          aria-label="Bill total paid"
          aria-invalid={invalid}
          aria-describedby={invalid ? 'bill-total-error' : undefined}
          disabled={saving}
          value={value}
          onChange={(e) => {
            userEdited.current = true
            setValue(e.target.value)
          }}
          onBlur={commit}
          placeholder={(subtotalCents / 100).toFixed(2)}
          className="w-full border-none bg-transparent text-xl font-receipt focus:outline-none"
        />
      </div>
      {parsed != null && (
        <div className="flex flex-wrap items-center gap-2 text-sm text-foreground-muted">
          <span className="font-receipt">{delta >= 0 ? '+' : ''}{formatCents(delta)} compared with subtotal {formatCents(subtotalCents)}</span>
          <Badge>{pct.toFixed(1)}%</Badge>
          {fromReceipt && !userEdited.current && <Badge>From receipt</Badge>}
        </div>
      )}
      {invalid && <p id="bill-total-error" role="alert" className="text-sm text-warning">Enter a non-negative amount with up to two decimal places.</p>}
      {value.trim() === '' && (
        <Button
          size="sm"
          variant="ghost"
          className="self-start"
          disabled={saving}
          onClick={() => {
            userEdited.current = true
            setValue((subtotalCents / 100).toFixed(2))
            void persist(subtotalCents)
          }}
        >
          Use subtotal
        </Button>
      )}
      {saving && <Badge>Saving total</Badge>}
      {saveError && <div role="alert" className="space-y-2 text-sm text-warning"><p>{saveError}</p><Button variant="secondary" disabled={parsed === null || saving} onClick={commit}>Try saving again</Button></div>}
    </div>
  )
}
