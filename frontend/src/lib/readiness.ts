import type { BreakdownResult } from './api'

export function splitReadiness(result: BreakdownResult | undefined, itemCount: number, peopleCount: number, totalPaidCents: number | null, publicView = false) {
  const allocated = result?.people.reduce((sum, person) => sum + person.owedCents, 0) ?? 0
  const unallocatedCents = result && totalPaidCents != null ? totalPaidCents - allocated : null
  let reason: string | null = null
  if (!result) reason = 'Calculating split…'
  else if (itemCount === 0) reason = publicView ? 'This bill has no items yet.' : 'Add at least one item.'
  else if (peopleCount === 0) reason = publicView ? 'The people sharing this bill have not been added yet.' : 'Add the people sharing this bill.'
  else if (totalPaidCents == null) reason = publicView ? 'The bill owner has not entered the total paid yet.' : 'Enter the total paid, including tax, fees and tip.'
  else if ((result.unassignedDishIds?.length ?? 0) > 0) {
    const count = result.unassignedDishIds!.length
    reason = `${count} ${count === 1 ? 'item is' : 'items are'} still unassigned.`
  } else if (unallocatedCents !== 0) reason = 'The allocated amounts do not match the total paid.'
  return { canShare: reason === null, reason, unallocatedCents }
}
