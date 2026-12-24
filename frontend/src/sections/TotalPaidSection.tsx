import { useEffect, useRef, useState } from 'react'
import { formatCents } from '../lib/split'
import { parseTotalCents } from '../lib/parseTotal'
import { Button } from '../components/ui/Button'
import { Badge } from '../components/ui/Badge'

const dollars = (cents: number | null) => cents == null ? '' : (cents / 100).toFixed(2)

export function TotalPaidSection({ subtotalCents, totalPaidCents, billRevision, onSave, onDirtyChange }: {
  billRevision?: string
  subtotalCents: number
  totalPaidCents: number | null
  onSave: (cents: number, revision?: string) => Promise<void>
  onDirtyChange?: (dirty: boolean) => void
}) {
  const editor = useRef<HTMLDivElement>(null)
  const [value, setValue] = useState(() => dollars(totalPaidCents))
  const valueRef = useRef(value)
  const [dirty, setDirty] = useState(false)
  const dirtyRef = useRef(false)
  const baseline = useRef(totalPaidCents)
  const baselineRevision = useRef(billRevision)
  const latestServer = useRef(totalPaidCents)
  latestServer.current = totalPaidCents
  const [conflict, setConflict] = useState(false)
  const [saving, setSaving] = useState(false)
  const pending = useRef(false)
  const [error, setError] = useState<string | null>(null)
  const dirtyCallback = useRef(onDirtyChange)
  dirtyCallback.current = onDirtyChange
  useEffect(() => { dirtyCallback.current?.(dirty) }, [dirty])

  function markDirty(next: boolean) { dirtyRef.current = next; setDirty(next) }
  function showValue(next: string) { valueRef.current = next; setValue(next) }
  useEffect(() => {
    if (!dirtyRef.current || (valueRef.current.trim() !== '' && parseTotalCents(valueRef.current) === totalPaidCents)) {
      showValue(dollars(totalPaidCents))
      baseline.current = totalPaidCents
      baselineRevision.current = billRevision
      markDirty(false)
      setConflict(false)
    } else if (totalPaidCents !== baseline.current || baselineRevision.current !== billRevision) setConflict(true)
  }, [totalPaidCents, billRevision])

  const parsed = parseTotalCents(value)
  const invalid = value.trim() !== '' && (parsed === null || parsed > 500_000_000)
  const delta = parsed != null ? parsed - subtotalCents : 0
  const pct = subtotalCents > 0 ? (delta / subtotalCents) * 100 : 0

  function useSavedTotal() {
    showValue(dollars(latestServer.current))
    baseline.current = latestServer.current
    markDirty(false)
    setConflict(false)
    setError(null)
  }
  async function save(cents: number | null, force = false) {
    if (pending.current) return
    if (!dirtyRef.current && cents === latestServer.current) return
    if (cents == null || cents < 0 || cents > 500_000_000) {
      setError('Enter a valid nonnegative total with up to two decimal places.')
      return
    }
    if (!force && ((latestServer.current !== baseline.current && latestServer.current !== cents) || (dirtyRef.current && baselineRevision.current !== billRevision))) {
      setConflict(true)
      return
    }
    const serverAtStart = latestServer.current
    pending.current = true
    setSaving(true)
    setError(null)
    try {
      if (billRevision) await onSave(cents, force || !dirtyRef.current ? billRevision : baselineRevision.current)
      else await onSave(cents)
      // Keep authoritative updates that arrived while saving, including when
      // this editor stays mounted inside a collapsed section.
      const accepted = latestServer.current !== serverAtStart && latestServer.current !== cents ? latestServer.current : cents
      showValue(dollars(accepted))
      baseline.current = accepted
      markDirty(false)
      setConflict(false)
    } catch { setError('Could not save total. Your entry is still here. Try again or use the saved total.') }
    finally { pending.current = false; setSaving(false) }
  }

  return <div ref={editor} className="flex flex-col gap-2">
    <label htmlFor="total-paid" className="text-sm">Total paid, including tax, fees and tip ($)</label>
    <div className="flex items-center gap-2 rounded-lg border border-border bg-surface px-4 py-3">
      <span className="text-lg">$</span>
      <input id="total-paid" inputMode="decimal" value={value} readOnly={saving} disabled={saving} aria-invalid={invalid}
        onChange={(event) => {
          if (!dirtyRef.current) { baseline.current = latestServer.current; baselineRevision.current = billRevision }
          markDirty(true)
          showValue(event.target.value)
          setError(null)
        }}
        onBlur={(event) => {
          if (event.relatedTarget instanceof Node && editor.current?.contains(event.relatedTarget)) return
          if (dirtyRef.current) void save(parseTotalCents(valueRef.current))
        }}
        onKeyDown={(event) => { if (event.key === 'Enter') event.currentTarget.blur() }}
        placeholder="Enter total paid"
        className="w-full border-none bg-transparent text-xl font-receipt focus:outline-none" />
    </div>
    {saving && <p role="status" className="text-xs text-foreground-muted">Saving total…</p>}
    {conflict && <div role="alert" className="rounded-lg border border-warning p-3 text-sm text-warning">
      <p>The saved total changed to {totalPaidCents == null ? 'not entered' : formatCents(totalPaidCents)} while you were editing. Choose which value to keep.</p>
      <div className="mt-2 flex flex-col gap-2">
        <Button variant="secondary" disabled={saving} onClick={useSavedTotal}>Use updated total</Button>
        <Button disabled={saving} onClick={() => void save(parsed, true)}>Save my total instead</Button>
      </div>
    </div>}
    {error && <p role="alert" className="text-sm text-danger">{error}</p>}
    {dirty && !conflict && !saving && <div className="flex gap-2">
      <Button onClick={() => void save(parsed)}>Save total</Button>
      <Button variant="secondary" onClick={useSavedTotal}>Use saved total</Button>
    </div>}
    {parsed != null && <div className="flex flex-wrap items-center gap-2 text-sm text-foreground-muted">
      <span className="font-receipt">{delta >= 0 ? '+' : ''}{formatCents(delta)} compared with subtotal {formatCents(subtotalCents)}</span><Badge>{pct.toFixed(1)}%</Badge>
    </div>}
    {parsed == null && !dirty && <Button variant="ghost" className="self-start" onClick={() => {
      baseline.current = latestServer.current
      showValue(dollars(subtotalCents))
      markDirty(true)
      void save(subtotalCents)
    }}>Use subtotal</Button>}
  </div>
}
