import { Receipt } from 'lucide-react'
import { Badge } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import type { SessionSummary } from '../../lib/api'
import { formatDate } from '../../lib/date'
import { formatCents } from '../../lib/split'
import { plural } from './tabPresentation'

export const TAB_BILL_LIMIT = 50

export function BillInfo({ bill }: { bill: SessionSummary }) {
  return <>
    {bill.hasReceipt && <Receipt size={16} aria-hidden="true" className="shrink-0 text-foreground-muted" />}
    <span className="min-w-0 flex-1 break-words">
      <span className="block font-medium">{bill.title ?? bill.restaurantName ?? 'Untitled bill'}</span>
      <span className="block text-xs text-foreground-muted">{bill.billDate ? formatDate(bill.billDate, true) : `Updated ${formatDate(bill.updatedAt)}`}</span>
    </span>
    {bill.totalPaidCents == null ? <Badge tone="attention">No total</Badge> : <span className="shrink-0 text-right">
      <span className="block font-receipt text-sm font-medium">{formatCents(bill.totalPaidCents)}</span>
      <span className="block text-xs text-foreground-muted">{bill.totalSource === 'derived' || bill.itemsNeedReview || bill.totalNeedsReview ? 'Provisional' : 'Total paid'}</span>
    </span>}
  </>
}

type PickerProps = {
  bills: SessionSummary[]
  selected: string[]
  onChange: (ids: string[]) => void
  onCancel: () => void
  onContinue: () => void
  existingCount?: number
  busy?: boolean
  error?: string
}

export function BillPicker({ bills, selected, onChange, onCancel, onContinue, existingCount, busy, error }: PickerProps) {
  const count = (existingCount ?? 0) + selected.length
  const full = count >= TAB_BILL_LIMIT
  return <>
    <ul className="flex flex-col gap-2">
      {bills.map(bill => {
        const checked = selected.includes(bill.id)
        return <li key={bill.id}>
          <label className="flex min-h-11 cursor-pointer items-center gap-3 rounded-lg border border-border bg-surface px-3 py-3 has-checked:border-primary has-checked:bg-primary-soft has-disabled:cursor-default">
            <input type="checkbox" className="size-5 shrink-0 accent-primary" checked={checked}
              disabled={busy || (full && !checked)}
              onChange={() => onChange(checked ? selected.filter(id => id !== bill.id) : [...selected, bill.id])} />
            <BillInfo bill={bill} />
          </label>
        </li>
      })}
    </ul>
    <div className="fixed inset-x-0 bottom-0 z-10 mx-auto flex max-w-md flex-col gap-2 border-t border-border bg-background p-4">
      {error && <p role="alert" className="text-sm text-warning">{error}</p>}
      <div role="status" aria-live="polite" aria-atomic="true" className="flex flex-wrap items-center gap-2 text-sm">
        <Badge>{plural(selected.length, 'bill')} selected</Badge>
        {full ? <span>Limit of {TAB_BILL_LIMIT} bills per Tab</span> : selected.length === 0 && <span>Choose at least one bill</span>}
      </div>
      <div className="flex gap-2">
        <Button variant="secondary" disabled={busy} onClick={onCancel}>Cancel</Button>
        <Button className="flex-1" disabled={busy || !selected.length || count > TAB_BILL_LIMIT} onClick={onContinue}>
          {existingCount === undefined ? 'Name Tab' : busy ? 'Adding…' : selected.length ? `Add ${plural(selected.length, 'bill')}` : 'Add bills'}
        </Button>
      </div>
    </div>
  </>
}
