import type { BreakdownResult } from './api'

export function splitReadiness(result: BreakdownResult | undefined, itemCount: number, peopleCount: number, totalPaidCents: number | null) {
  const allocated = result?.people.reduce((sum, person) => sum + person.owedCents, 0) ?? 0
  const unallocatedCents = result && totalPaidCents != null ? totalPaidCents - allocated : null
  let reason: string | null = null
  if (!result) reason = 'Calculating split…'
  else if (itemCount === 0) reason = 'Add at least one item.'
  else if (peopleCount === 0) reason = 'Add the people sharing this bill.'
  else if (totalPaidCents == null) reason = 'Enter the total paid, including tax and tip.'
  else if ((result.unassignedDishIds?.length ?? 0) > 0) {
    const count = result.unassignedDishIds!.length
    reason = `${count} ${count === 1 ? 'item is' : 'items are'} still unassigned.`
  } else if (unallocatedCents !== 0) reason = 'The allocated amounts do not match the total paid.'
  return { canShare: reason === null, reason, unallocatedCents }
}
