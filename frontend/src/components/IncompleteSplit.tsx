import { formatCents } from '../lib/split'
import type { splitReadiness } from '../lib/readiness'

export function IncompleteSplit({ readiness, publicView = false }: {
  readiness: ReturnType<typeof splitReadiness>
  publicView?: boolean
}) {
  if (readiness.canShare) return null
  return <section role="status" className="rounded-lg border border-warning bg-warning-soft p-3 text-sm text-warning">
    <h2 className="font-semibold">Incomplete split — provisional amounts</h2>
    <p>{readiness.reason}</p>
    {readiness.unallocatedCents != null && <p className="mt-1 font-receipt">Unallocated: {formatCents(readiness.unallocatedCents)}</p>}
    <p className="mt-1 text-xs">{publicView ? 'The bill owner is still editing. Do not treat these as final amounts.' : 'Finish editing before sharing. Review does not send or collect payments.'}</p>
  </section>
}
