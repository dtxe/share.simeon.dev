import { formatCents } from '../lib/split'
import type { splitReadiness } from '../lib/readiness'

export function IncompleteSplit({ readiness }: {
  readiness: ReturnType<typeof splitReadiness>
}) {
  if (readiness.canShare) return null
  return <section role="status" className="rounded-lg border border-warning bg-warning-soft p-3 text-sm text-warning">
    <h2 className="font-semibold">Incomplete split — provisional amounts</h2>
    <p>{readiness.reason}</p>
    {readiness.unallocatedCents != null && <p className="mt-1 font-receipt">Unallocated: {formatCents(readiness.unallocatedCents)}</p>}
  </section>
}
