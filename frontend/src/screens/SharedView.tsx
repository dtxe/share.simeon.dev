import { useParams } from 'wouter'
import { useQuery } from '@tanstack/react-query'
import { api } from '../lib/api'
import { formatCents } from '../lib/split'
import { PersonBreakdownCard } from '../components/PersonBreakdownCard'
import { ReceiptImage } from '../components/ReceiptImage'
import { AllocationExplanation } from '../components/AllocationExplanation'
import { IncompleteSplit } from '../components/IncompleteSplit'
import { splitReadiness } from '../lib/readiness'
import { formatDate } from '../lib/date'

export default function SharedView() {
  const { token } = useParams<{ token: string }>()
  const { data, isLoading, isError } = useQuery({
    queryKey: ['publicView', token],
    queryFn: () => api.getPublicView(token!),
    enabled: !!token, refetchOnWindowFocus: true,
  })

  if (isLoading) {
    return <p className="p-8 text-center text-sm text-foreground-muted">Loading…</p>
  }
  if (isError || !data) {
    return (
      <div className="mx-auto flex min-h-full max-w-md flex-col items-center justify-center gap-3 p-8 text-center">
        <p className="text-sm text-foreground-muted">This link isn't valid.</p>
        <a href="/" className="text-sm font-medium text-primary underline">
          Split your own receipt
        </a>
      </div>
    )
  }

  const dishes = data.dishes ?? []
  const portions = data.portions ?? []
  const canExpand = data.dishes !== undefined

  const subtotalCents = data.subtotalCents
  const totalPaidCents = data.totalPaidCents
  const adjustment = totalPaidCents != null ? totalPaidCents - subtotalCents : null
  const readiness = splitReadiness(data.result, data.dishes?.length ?? 1, data.people.length, totalPaidCents, true)

  return (
    <div className="mx-auto flex max-w-md flex-col gap-4 p-5">
      <IncompleteSplit readiness={readiness} />
      {data.provisional && <p role="status" className="rounded-lg bg-warning-soft p-3 text-sm">These shares are provisional until the receipt is checked.</p>}
      <header className="pt-4 text-center">
        <h1 className="text-2xl font-semibold">{data.title ?? data.restaurantName ?? 'Bill split'}</h1>
        {data.billDate && <p className="text-sm text-foreground-muted">{formatDate(data.billDate, true)}</p>}
      </header>

      <div className="flex flex-col gap-1 rounded-xl border border-border bg-surface p-4 font-receipt text-sm">
        <div className="flex justify-between">
          <span className="text-foreground-muted">Subtotal</span>
          <span>{formatCents(subtotalCents)}</span>
        </div>
        {adjustment != null && (
          <div className="flex justify-between border-t border-dashed border-border pt-1">
            <span className="text-foreground-muted">{adjustment >= 0 ? 'Tax, fees & tip' : 'Discount'}</span>
            <span>{formatCents(adjustment)}</span>
          </div>
        )}
        <div className="flex justify-between border-t border-dashed border-border pt-1 text-base font-semibold">
          <span>Total paid</span>
          <span>{totalPaidCents != null ? formatCents(totalPaidCents) : '—'}</span>
        </div>
      </div>

      <AllocationExplanation />

      {data.notes && (
        <section className="rounded-xl border border-border bg-surface p-4">
          <h2 className="text-sm font-medium">Notes</h2>
          <p className="mt-2 whitespace-pre-wrap text-sm leading-6 text-foreground-muted">{data.notes}</p>
        </section>
      )}

      <div className="flex flex-col gap-2">
        {data.result.people.map((p) => {
          const person = data.people.find((person) => person.id === p.personId)
          if (!person) return null
          return canExpand ? (
            <PersonBreakdownCard key={p.personId} person={person} owedCents={p.owedCents} dishes={dishes} portions={portions} adjustmentCents={adjustment} />
          ) : (
            <div key={p.personId} className="flex items-center justify-between rounded-xl border border-border bg-surface p-4">
              <span className="font-medium">{person.name}</span>
              <span className="font-receipt text-lg font-semibold">{formatCents(p.owedCents)}</span>
            </div>
          )
        })}
      </div>

      {data.hasReceipt && (
        <div className="flex justify-center">
          <ReceiptImage src={api.publicReceiptUrl(token!, data.receiptVersion)} size={128} />
        </div>
      )}

      <footer className="py-6 text-center text-xs text-foreground-subtle">
        <a href="https://share.simeon.dev" className="underline">
          Split your own receipt at share.simeon.dev
        </a>
      </footer>
    </div>
  )
}
