import type { ReactNode } from 'react'
import { Link } from 'wouter'
import { AlertCircle, ArrowRight, CheckCircle2, ChevronDown } from 'lucide-react'
import { Button } from '../../components/ui/Button'
import { Badge } from '../../components/ui/Badge'
import type { TabTotals } from '../../lib/api'
import { card, errorText } from './tabStyles'
import { formatCents } from '../../lib/split'
import { billFixHref, billIssues, plural, totalExclusionCopy, type DisplayBill } from './tabPresentation'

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
  const exclusions = totalExclusionCopy(bills)
  return <section className={`${card} space-y-3`} aria-label="Tab total">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <span className="text-sm text-foreground-muted">People’s total</span>
      <Badge tone={totals.complete ? 'positive' : 'attention'}>
        {totals.complete && <CheckCircle2 size={12} aria-hidden="true" />}
        {totals.complete ? 'All bills included' : 'So far'}
      </Badge>
    </div>
    <p className="font-receipt text-2xl font-semibold tabular-nums">{formatCents(totals.allocatedCents)}</p>
    {exclusions && <p className="text-sm text-foreground-muted">{exclusions}</p>}
  </section>
}

export function TabCalculationDetails({ totals }: { totals: TabTotals }) {
  return <details className="border-t border-dashed border-border pt-2 text-sm">
      <summary className="flex min-h-11 cursor-pointer list-none items-center justify-between gap-2 text-foreground-muted [&::-webkit-details-marker]:hidden">
        How totals add up <ChevronDown size={16} aria-hidden="true" />
      </summary>
      <dl className="space-y-2 pb-1">
        <div className="flex justify-between gap-3"><dt>Bill totals entered</dt><dd className="font-receipt">{formatCents(totals.knownTotalPaidCents)}</dd></div>
        <div className="flex justify-between gap-3"><dt>Shares shown below</dt><dd className="font-receipt">{formatCents(totals.allocatedCents)}</dd></div>
        {totals.allocationGapCents !== 0 && <div className="flex justify-between gap-3"><dt>{totals.allocationGapCents > 0 ? 'Still to split' : 'Shares above bill totals'}</dt><dd className="font-receipt">{formatCents(Math.abs(totals.allocationGapCents))}</dd></div>}
        {totals.pendingCents !== 0 && <div><div className="flex justify-between gap-3"><dt>Shown as separate people</dt><dd className="font-receipt">{formatCents(totals.pendingCents)}</dd></div><p className="mt-1 text-xs text-foreground-muted">Included above, but the person still needs to be confirmed.</p></div>}
      </dl>
    </details>
}

export function TabIssues({ totals, bills, tabId, onReviewPeople }: {
  totals: TabTotals
  bills: DisplayBill[]
  tabId?: string
  onReviewPeople?: () => void
}) {
  const issues = bills.flatMap(bill => billIssues(bill).map(issue => ({ bill, issue })))
  if (!issues.length && !totals.pendingPeopleCount) return null
  const owner = !!tabId
  return <section className="space-y-3 rounded-xl border border-warning/30 bg-warning-soft p-4" aria-label="Details to finish">
    <h2 className="flex items-center gap-2 font-semibold"><AlertCircle size={17} aria-hidden="true" />{owner ? 'Before using these amounts' : 'These amounts may change'}</h2>
    {issues.map(({ bill, issue }) => <div key={`${bill.id ?? bill.key}-${issue.kind}`} className="space-y-1 border-t border-warning/20 pt-3 text-sm">
      <div className="flex flex-wrap items-center gap-2"><strong>{bill.title}</strong><Badge tone="attention">{issue.badge}</Badge></div>
      <p>{owner ? issue.explanation : issue.publicExplanation}</p>
      {owner && bill.id && <Link href={billFixHref(bill.id, tabId!, issue.section)} className="inline-flex min-h-11 items-center gap-2 font-medium text-primary underline">
        {issue.action}<ArrowRight size={14} aria-hidden="true" /><span className="sr-only"> for {bill.title}</span>
      </Link>}
    </div>)}
    {totals.pendingPeopleCount > 0 && <div className="space-y-1 border-t border-warning/20 pt-3 text-sm">
      <div className="flex flex-wrap items-center gap-2"><strong>People</strong><Badge tone="attention">{plural(totals.pendingPeopleCount, 'person', 'people')} to confirm</Badge></div>
      <p>{owner ? 'New bill entries are shown separately until you confirm who they belong to.' : 'Some bill entries are shown separately while the person who shared this Tab confirms who they belong to.'}</p>
      {owner && onReviewPeople && <Button variant="ghost" className="-ml-3 px-3 underline" onClick={onReviewPeople}>{totals.pendingPeopleCount === 1 ? 'Confirm person' : 'Review people'}<ArrowRight size={14} aria-hidden="true" /></Button>}
    </div>}
    {!owner && <p className="border-t border-warning/20 pt-3 text-sm font-medium">Check with the person who shared this Tab before paying.</p>}
  </section>
}

export function BillStatus({ bill, owner, tabId }: { bill: DisplayBill; owner: boolean; tabId?: string }) {
  const issues = billIssues(bill)
  return <div className={`${card} space-y-2`}>
    <div className="flex items-start justify-between gap-3"><strong className="min-w-0 break-words">{bill.title}</strong><PersonMoney amount={bill.missingTotal ? null : bill.totalPaidCents} /></div>
    {bill.billDate && <p className="text-xs text-foreground-muted">{new Date(bill.billDate).toLocaleDateString()}</p>}
    {issues.length > 0 && <div className="flex flex-wrap gap-1.5">{issues.map(issue => <Badge tone="attention" key={issue.kind}>{issue.badge}</Badge>)}</div>}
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
