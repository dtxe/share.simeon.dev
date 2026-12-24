import { useState } from 'react'
import type { UseMutationResult } from '@tanstack/react-query'
import { ChevronDown, Plus, Trash2 } from 'lucide-react'
import { Drawer } from 'vaul'
import { Badge } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { Section } from '../../components/ui/Section'
import { useUnsavedWarning } from '../../hooks/useUnsavedWarning'
import { ApiError, type TabDetail, type TabPaymentChange } from '../../lib/api'
import { parseTotalCents } from '../../lib/parseTotal'
import { formatCents } from '../../lib/split'
import { BalanceList, BillStatus } from './TabCommon'
import { billIssues, plural } from './tabPresentation'
import { card, errorText, field } from './tabStyles'

// A Tab can include 50 bills of up to $5 million each.
const maxPaymentCents = 50 * 500_000_000

type PaymentWrite = UseMutationResult<TabDetail, Error, TabPaymentChange>
type Props = { tab: TabDetail; write: PaymentWrite }

function personOptions(tab: TabDetail) {
  const names = new Set<string>()
  const duplicates = new Set<string>()
  for (const { name } of tab.people) {
    if (names.has(name)) duplicates.add(name)
    names.add(name)
  }
  return tab.people.map(({ id, name, contributions }, index) => {
    const bill = tab.bills.find(item => item.id === contributions[0]?.billId)
    const label = duplicates.has(name) ? [name, bill?.title, '#' + (index + 1)].filter(Boolean).join(' · ') : name
    return { id, label }
  })
}

export function TabPayments({ tab, write }: Props) {
  const missing = tab.bills.filter(bill => !bill.payerId).length
  const [expanded, setExpanded] = useState<boolean | null>(null)
  const [recording, setRecording] = useState<TabDetail | null>(null)
  const open = expanded ?? (tab.bills.length <= 2 && (
    tab.bills.some(bill => billIssues(bill).length > 0) || (missing > 0 && tab.people.length > 0)
  ))
  const options = personOptions(tab)
  const names = new Map(options.map(p => [p.id, p.label]))
  const ready = tab.people[0]?.balanceCents != null
  const canRecord = tab.bills.length > 0 && options.length >= 2
  const saving = write.isPending
  const applying = saving && 'payer' in write.variables ? write.variables.payer : null
  const failedPayer = write.isError && 'payer' in write.variables ? write.variables.payer : null
  const failedBill = tab.bills.find(bill => bill.id === failedPayer?.billId)

  return <>
    {tab.bills.length > 0 && <Section title={options.length ? 'Bills & payers' : 'Bills'} open={open} onToggle={() => setExpanded(!open)}
      summary={<Badge>{missing && options.length ? `${missing} to set` : plural(tab.bills.length, 'bill')}</Badge>}>
      <div className="space-y-2">
        {options.length === 0 && tab.billPeople.length > 0 && <p className="text-sm text-foreground-muted">Confirm people to choose who paid.</p>}
        {options.length > 0 && <p className="text-xs text-foreground-muted">Anyone with the Tab link can see payers and balances.</p>}
        {tab.bills.map(bill => <BillStatus key={bill.id} bill={bill} owner tabId={tab.id}>
          {options.length > 0 && <label className="flex items-center gap-3 text-sm">
            <span className="shrink-0">Paid by</span>
            <select className={`${field} min-w-0 flex-1`} disabled={saving} aria-label={`Who paid for ${bill.title}?`}
              value={applying?.billId === bill.id ? applying.personId : bill.payerId ?? ''}
              onChange={event => {
                setExpanded(true)
                write.mutate({ revision: tab.revision, payer: { billId: bill.id, personId: event.target.value } })
              }}>
              <option value="">{bill.payerId ? 'Clear payer' : 'Choose payer'}</option>
              {options.map(p => <option key={p.id} value={p.id}>{p.label}</option>)}
            </select>
          </label>}
          {failedBill === bill && <p role="alert" className="text-sm text-warning">{errorText(write.error)}</p>}
        </BillStatus>)}
      </div>
    </Section>}

    {(ready || canRecord || tab.payments.length > 0) && <section className={`${card} space-y-3`} aria-label="Payments">
      {ready ? <BalanceList people={tab.people} /> : <>
        <h2 className="font-semibold">Payments</h2>
        {canRecord && <p className="text-sm text-foreground-muted">{missing ? 'Choose who paid each bill to see balances.' : 'Finish splitting the bills and confirming people to see balances.'}</p>}
      </>}
      {canRecord && <Button variant="secondary" className="w-full" disabled={saving} onClick={() => { write.reset(); setRecording(tab) }}>
        <Plus size={16} aria-hidden="true" />Record payment
      </Button>}
      {tab.payments.length > 0 && <details className="group border-t border-dashed border-border text-sm">
        <summary className="flex min-h-11 cursor-pointer list-none items-center justify-between gap-2 [&::-webkit-details-marker]:hidden">
          <span>Payment history <Badge>{tab.payments.length}</Badge></span>
          <ChevronDown size={16} aria-hidden="true" className="group-open:rotate-180" />
        </summary>
        {tab.payments.map(payment => {
          const description = `${names.get(payment.fromId)} paid ${names.get(payment.toId)}`
          const amount = formatCents(payment.amountCents)
          return <div key={payment.id} className="flex items-center gap-2 border-t border-border py-2">
            <div className="min-w-0 flex-1 break-words">{description}
              <time className="block text-xs text-foreground-muted" dateTime={payment.createdAt}>{new Date(payment.createdAt).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })}</time>
            </div>
            <span className="font-receipt">{amount}</span>
            <Button variant="destructive" className="w-11 shrink-0 px-0" disabled={saving} aria-label={`Remove payment of ${amount} · ${description}`}
              onClick={() => {
                if (window.confirm(`Remove this payment? ${description} ${amount}. This only changes the Tab record.`)) {
                  write.mutate({ revision: tab.revision, removePaymentId: payment.id })
                }
              }}><Trash2 size={16} aria-hidden="true" /></Button>
          </div>
        })}
      </details>}
    </section>}
    {write.error && !recording && !failedBill && <p role="alert" className="text-sm text-warning">{errorText(write.error)}</p>}
    {recording && <PaymentDrawer tab={recording} write={write} close={() => { setRecording(null); write.reset() }} />}
  </>
}

function PaymentDrawer({ tab, write, close }: Props & { close: () => void }) {
  const options = personOptions(tab)
  const debtors = tab.people.filter(p => (p.balanceCents ?? 0) < 0)
  const creditors = tab.people.filter(p => (p.balanceCents ?? 0) > 0)
  const [fromId, setFrom] = useState(debtors.length === 1 ? debtors[0].id : '')
  const [toId, setTo] = useState(creditors.length === 1 ? creditors[0].id : '')
  const [amount, setAmount] = useState('')
  useUnsavedWarning(!!amount)
  const cents = parseTotalCents(amount)
  const valid = cents !== null && cents > 0 && cents <= maxPaymentCents
  const suggested = Math.min(
    -(debtors.find(p => p.id === fromId)?.balanceCents ?? 0),
    creditors.find(p => p.id === toId)?.balanceCents ?? 0,
  )
  const busy = write.isPending
  const stale = write.error instanceof ApiError && write.error.status === 409
  return <Drawer.Root open onOpenChange={open => { if (!open && !busy) close() }}>
    <Drawer.Portal>
      <Drawer.Overlay className="fixed inset-0 z-40 bg-overlay" />
      <Drawer.Content className="fixed inset-x-0 bottom-0 z-50 mx-auto max-h-[90dvh] max-w-md overflow-y-auto rounded-t-2xl bg-surface p-5 pb-8">
        <Drawer.Title className="text-lg font-semibold">Record payment</Drawer.Title>
        <Drawer.Description className="my-3 text-sm text-foreground-muted">Log money already sent. Only you can see the payment history. Shared balances update automatically.</Drawer.Description>
        <form onSubmit={event => {
          event.preventDefault()
          if (!busy && !stale && valid && fromId && toId && fromId !== toId) {
            write.mutate({ revision: tab.revision, payment: { fromId, toId, amountCents: cents } }, { onSuccess: close })
          }
        }}>
          <fieldset disabled={busy} className="space-y-3 text-sm">
            <label className="block">From
              <select className={field} value={fromId} onChange={event => { setFrom(event.target.value); if (event.target.value === toId) setTo('') }}>
                <option value="">Choose sender</option>
                {options.map(p => <option key={p.id} value={p.id}>{p.label}</option>)}
              </select>
            </label>
            <label className="block">To
              <select className={field} value={toId} onChange={event => setTo(event.target.value)}>
                <option value="">Choose recipient</option>
                {options.filter(p => p.id !== fromId).map(p => <option key={p.id} value={p.id}>{p.label}</option>)}
              </select>
            </label>
            <label className="block">Amount in USD
              <input className={`${field} font-receipt text-base`} inputMode="decimal" placeholder="0.00" value={amount} onChange={event => setAmount(event.target.value)} />
            </label>
            {amount && !valid && <p className="text-warning">{cents !== null && cents > maxPaymentCents ? `The maximum payment is ${formatCents(maxPaymentCents)}.` : 'Enter a positive amount with up to two decimal places.'}</p>}
            {suggested > 0 && <Button variant="ghost" className="px-0" onClick={() => setAmount((suggested / 100).toFixed(2))}>Use {formatCents(suggested)} remaining</Button>}
            {write.error && <p role="alert" className="text-warning">{stale ? 'This Tab changed. Close this form and check the latest payments before recording another.' : errorText(write.error)}</p>}
            <div className="flex gap-2">
              <Button variant="secondary" className="flex-1" onClick={close}>Cancel</Button>
              <Button type="submit" className="flex-1" disabled={busy || stale || !valid || !fromId || !toId}>{busy ? 'Saving…' : 'Save payment'}</Button>
            </div>
          </fieldset>
        </form>
      </Drawer.Content>
    </Drawer.Portal>
  </Drawer.Root>
}
