import type { ReactNode } from 'react'
import { Link } from 'wouter'
import { ArrowRight, ChevronDown, ListChecks, Trash2 } from 'lucide-react'
import { ReceiptImage } from '../../components/ReceiptImage'
import { Button } from '../../components/ui/Button'
import { Badge } from '../../components/ui/Badge'
import type { SharedTabPayment, TabTotals } from '../../lib/api'
import { card, errorText } from './tabStyles'
import { formatCents } from '../../lib/split'
import { billFixHref, billIssues, billTotalNote, knownPersonAmount, plural, type DisplayBill } from './tabPresentation'

export function LoadingError({ error, retry }: { error: unknown; retry: () => void }) {
  return <main className="mx-auto max-w-md p-6">{error ? <><p role="alert">{errorText(error)}</p><Button variant="secondary" onClick={retry}>Try again</Button></> : <p>Loading Tab…</p>}</main>
}

export function PersonMoney({ amount, provisional = false }: { amount: number | null; provisional?: boolean }) {
  return <span className="flex shrink-0 flex-col items-end gap-1">
    {amount === null
      ? <Badge aria-label="Amount not entered: the bill has no total">Amount not entered</Badge>
      : <span className="font-receipt tabular-nums">{formatCents(amount)}</span>}
    {amount !== null && provisional && <Badge tone="attention">So far</Badge>}
  </span>
}

export function TabTotalsCard({ totals, bills }: { totals: TabTotals; bills: DisplayBill[] }) {
  if (!bills.length) return null
  const amount = knownPersonAmount(totals.allocatedCents, bills)
  return <section className="space-y-1 text-sm text-foreground-muted" aria-label="Total shared">
    <div className="flex flex-wrap items-center gap-2">
      <span>Total shared</span>
      {!totals.complete && <Badge tone="attention">So far</Badge>}
      <span className="ml-auto font-receipt tabular-nums">{amount === null ? <Badge>Totals not entered</Badge> : formatCents(amount)}</span>
    </div>
    {bills.map(bill => {
      const note = billTotalNote(bill)
      return note && <p key={bill.id ?? bill.key} className="break-words">{note}</p>
    })}
  </section>
}

export function TabIssues({ totals, bills, tabId, onReviewPeople }: {
  totals: TabTotals
  bills: DisplayBill[]
  tabId?: string
  onReviewPeople?: () => void
}) {
  const issues = bills.flatMap(bill => billIssues(bill).map(issue => ({ bill, issue })))
  if (!tabId || (!issues.length && !totals.pendingPeopleCount)) return null
  return <section className={`${card} space-y-3`} aria-label="Details to finish">
    <h2 className="flex items-center gap-2 font-semibold"><ListChecks size={17} aria-hidden="true" />To finish</h2>
    {issues.map(({ bill, issue }) => <div key={`${bill.id ?? bill.key}-${issue.kind}`} className="border-t border-border pt-3 text-sm">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0"><strong className="block">{bill.title}</strong><Badge tone="attention" className="mt-1">{issue.badge}</Badge></div>
        {bill.id && <Link href={billFixHref(bill.id, tabId, issue.section)} className="inline-flex min-h-11 shrink-0 items-center gap-1 text-primary underline">{issue.action}<ArrowRight size={14} aria-hidden="true" /><span className="sr-only"> for {bill.title}</span></Link>}
      </div>
      <details className="mt-1 text-xs text-foreground-muted"><summary className="flex min-h-9 cursor-pointer items-center">Why this matters</summary><p className="pb-2">{issue.explanation}</p></details>
    </div>)}
    {totals.pendingPeopleCount > 0 && <div className="flex items-center justify-between gap-3 border-t border-border pt-3 text-sm">
      <div className="min-w-0"><strong className="block">People</strong><Badge tone="attention" className="mt-1">{plural(totals.pendingPeopleCount, 'person', 'people')} to confirm</Badge></div>
      {onReviewPeople && <Button variant="ghost" className="shrink-0 px-2 underline" onClick={onReviewPeople}>{totals.pendingPeopleCount === 1 ? 'Confirm person' : 'Review people'}</Button>}
    </div>}
  </section>
}

export function BillStatus({ bill, owner, tabId, children, receiptUrl }: { bill: DisplayBill; owner: boolean; tabId?: string; children?: ReactNode; receiptUrl?: string }) {
  const issues = billIssues(bill)
  return <div className={`${card} space-y-2`}>
    <div className="flex items-start justify-between gap-3"><strong className="min-w-0 break-words">{bill.title}</strong><PersonMoney amount={bill.missingTotal ? null : bill.totalPaidCents} /></div>
    {receiptUrl && <ReceiptImage key={receiptUrl} src={receiptUrl} label={`View receipt photo for ${bill.title}`} size={88} />}
    {bill.billDate && <p className="text-xs text-foreground-muted">{new Date(bill.billDate).toLocaleDateString()}</p>}
    {issues.length > 0 && <div className="flex flex-wrap gap-1.5">{issues.map(issue => <Badge tone="attention" key={issue.kind}>{issue.badge}</Badge>)}</div>}
    {children}
    {owner && bill.id && (issues.length && tabId
      ? <Link href={billFixHref(bill.id, tabId, issues[0].section)} className="inline-flex min-h-11 items-center gap-2 text-sm text-primary underline">{issues[0].action}<ArrowRight size={14} aria-hidden="true" /><span className="sr-only"> for {bill.title}</span></Link>
      : <Link href={`/bill/${bill.id}/settle`} className="inline-flex min-h-11 items-center gap-2 text-sm text-primary">View bill<ArrowRight size={14} aria-hidden="true" /><span className="sr-only"> {bill.title}</span></Link>)}
  </div>
}

export function TabPersonCard({ name, amount, billCount, provisional, children }: {
  name: string
  amount: number | null
  billCount: number
  provisional: boolean
  children: ReactNode
}) {
  return <details className="group rounded-xl border border-border bg-surface px-4">
    <summary className="flex min-h-16 cursor-pointer list-none items-center gap-3 py-3 [&::-webkit-details-marker]:hidden">
      <div className="min-w-0 flex-1"><span className="block break-words font-medium">{name}</span><Badge className="mt-1">{plural(billCount, 'bill')}</Badge></div>
      <PersonMoney amount={amount} provisional={provisional} />
      <ChevronDown size={17} aria-hidden="true" className="shrink-0 text-foreground-muted transition-transform group-open:rotate-180" />
    </summary>
    <div className="border-t border-dashed border-border pb-2">{children}</div>
  </details>
}

export function BalanceList({ people }: { people: { name: string; balanceCents?: number | null }[] }) {
  if (!people.length || people.some(person => person.balanceCents == null)) return null
  return <div className="space-y-2" aria-live="polite">
    <div className="flex items-center justify-between gap-2">
      <h2 className="font-semibold">Balances</h2>
      {people.every(person => person.balanceCents === 0) && <Badge tone="positive">All settled</Badge>}
    </div>
    {people.map(({ name, balanceCents }, index) => <div key={index} className="flex items-baseline justify-between gap-2 text-sm">
      <span className="min-w-0 break-words">{name}</span>
      {balanceCents
        ? <span className={balanceCents > 0 ? 'shrink-0 text-primary' : 'shrink-0'}>
          {balanceCents > 0 ? 'Gets back' : 'Owes'} <strong className="font-receipt">{formatCents(Math.abs(balanceCents))}</strong>
        </span>
        : <span className="shrink-0 text-foreground-muted">Settled</span>}
    </div>)}
  </div>
}

export function PaymentHistory({ payments = [], saving, onRemove }: {
  payments: (SharedTabPayment & { id?: string })[]
  saving?: boolean
  onRemove?: (id: string) => void
}) {
  if (!payments.length) return null
  return <details className={`group text-sm ${onRemove ? 'border-t border-dashed border-border' : card}`}>
    <summary className="flex min-h-11 cursor-pointer list-none items-center justify-between gap-2 [&::-webkit-details-marker]:hidden">
      <span>Payment history <Badge>{payments.length}</Badge></span>
      <ChevronDown size={16} aria-hidden="true" className="group-open:rotate-180" />
    </summary>
    {payments.map(({ id, fromName, toName, amountCents, createdAt }, index) => {
      const description = `${fromName} paid ${toName}`
      const amount = formatCents(amountCents)
      return <div key={id ?? index} className="flex items-center gap-2 border-t border-border py-2">
        <div className="min-w-0 flex-1 break-words">{description}
          <time className="block text-xs text-foreground-muted" dateTime={createdAt}>{new Date(createdAt).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })}</time>
        </div>
        <span className="font-receipt">{amount}</span>
        {onRemove && id && <Button variant="destructive" className="w-11 shrink-0 px-0" disabled={saving} aria-label={`Remove payment of ${amount} · ${description}`}
          onClick={() => {
            if (window.confirm(`Remove this payment? ${description} ${amount}. This only changes the Tab record.`)) onRemove(id)
          }}><Trash2 size={16} aria-hidden="true" /></Button>}
      </div>
    })}
  </details>
}
