import { Link } from 'wouter'
import { Button } from '../../components/ui/Button'
import { ApiError, type TabBill, type TabTotals } from '../../lib/api'
import { formatCents } from '../../lib/split'

export const card = 'rounded-xl border border-border bg-surface p-4'
export const field = 'min-h-11 w-full rounded-lg border border-border bg-surface px-3 py-2'
export function errorText(error: unknown) {
  return error instanceof ApiError && error.status === 409
    ? 'This Tab or its bill roster changed. Reload and review your edits before saving.'
    : error instanceof Error ? error.message : 'Something went wrong.'
}
export function LoadingError({ error, retry }: { error: unknown; retry: () => void }) {
  return <main className="mx-auto max-w-md p-6">{error ? <><p role="alert">{errorText(error)}</p><Button variant="secondary" onClick={retry}>Try again</Button></> : <p>Loading Tab…</p>}</main>
}
export function TabTotalsCard({ totals }: { totals: TabTotals }) {
  const rows: [string, number][] = [['Known total paid', totals.knownTotalPaidCents], ['Allocated', totals.allocatedCents], ['Pending matching', totals.pendingCents], ['Allocation gap', totals.allocationGapCents]]
  return <section className={`${card} font-receipt text-sm`} aria-label="Tab totals">
    {rows.map(([label, value]) => <div key={label} className="flex justify-between gap-4 border-b border-dashed border-border py-2 last:border-0"><span>{label}</span><span className="tabular-nums">{formatCents(value)}</span></div>)}
    {!totals.complete && <p className="pt-3 text-warning">This Tab is incomplete. Amounts may change.</p>}
  </section>
}
export function BillStatus({ bill, owner }: { bill: TabBill; owner: boolean }) {
  const issues = [bill.missingTotal && 'Missing total paid', bill.unassignedDishCount > 0 && `${bill.unassignedDishCount} unassigned dishes`, bill.allocationGapCents !== 0 && `Allocation gap ${formatCents(bill.allocationGapCents)}`].filter(Boolean)
  return <div className={card}><div className="flex justify-between gap-3"><strong>{bill.title}</strong><span className="font-receipt tabular-nums">{bill.missingTotal ? '—' : formatCents(bill.totalPaidCents ?? 0)}</span></div>
    {issues.length > 0 && <div className="mt-2 text-sm text-warning"><p>Incomplete: {issues.join(' · ')}</p>{owner && <Link href={`/bill/${bill.id}`} className="inline-flex min-h-11 items-center underline">Fix this bill</Link>}</div>}
    {owner && issues.length === 0 && <Link href={`/bill/${bill.id}/settle`} className="mt-2 inline-flex min-h-11 items-center text-sm text-primary">View bill</Link>}
  </div>
}
