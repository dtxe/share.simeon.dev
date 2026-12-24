import type { Dish, Portion } from './api'

/**
 * Mirrors backend/internal/split/calculate.go's formula, for instant local
 * preview only while a user is actively adjusting shares. The Results
 * screen always reconciles against GET /sessions/:id/breakdown before
 * showing a number as final — this is never the source of truth.
 */
export function previewOwed(
  dishes: Pick<Dish, 'id' | 'unitPriceCents'>[],
  portions: Portion[],
  peopleIds: string[],
  totalPaidCents: number,
): Record<string, number> {
  const lineTotal = new Map<string, number>()
  const dishTotalShares = new Map<string, number>()
  for (const d of dishes) lineTotal.set(d.id, d.unitPriceCents)

  let subtotal = 0
  for (const total of lineTotal.values()) subtotal += total

  const raw = new Map<string, number>()
  for (const id of peopleIds) raw.set(id, 0)
  const personShares = new Map<string, Map<string, number>>()
  for (const p of portions) {
    // Use the same integer hundredths as the server before adding weights.
    const hundredths = Math.round(p.shares * 100)
    dishTotalShares.set(p.dishId, (dishTotalShares.get(p.dishId) ?? 0) + hundredths)
    if (!personShares.has(p.personId)) personShares.set(p.personId, new Map())
    const shares = personShares.get(p.personId)!
    shares.set(p.dishId, (shares.get(p.dishId) ?? 0) + hundredths)
  }
  for (const id of peopleIds) {
    let value = 0
    for (const d of dishes) {
      const total = dishTotalShares.get(d.id) ?? 0
      if (total > 0) value += ((personShares.get(id)?.get(d.id) ?? 0) / total) * d.unitPriceCents
    }
    raw.set(id, value)
  }

  const scale = subtotal > 0 ? totalPaidCents / subtotal : 0
  const ideals = peopleIds.map((id) => ({ id, value: (raw.get(id) ?? 0) * scale }))
  const out: Record<string, number> = {}
  for (const { id, value } of ideals) out[id] = Math.floor(value)
  // An assigned discount can leave the partial result negative. Match
  // Go's rounding away from zero at an exact half cent.
  const sum = ideals.reduce((total, person) => total + person.value, 0)
  const target = Math.sign(sum) * Math.round(Math.abs(sum))
  let leftover = target - Object.values(out).reduce((sum, cents) => sum + cents, 0)
  // Stable sorting preserves the API's people order for equal remainders.
  ideals.sort((a, b) => (b.value - Math.floor(b.value)) - (a.value - Math.floor(a.value)))
  for (const { id } of ideals) {
    if (leftover-- <= 0) break
    out[id]++
  }
  return out
}

export function unassignedDishIds(dishes: Dish[], portions: Portion[]): string[] {
  const totals = new Map<string, number>()
  for (const p of portions) totals.set(p.dishId, (totals.get(p.dishId) ?? 0) + p.shares)
  return dishes.filter((d) => (totals.get(d.id) ?? 0) <= 0).map((d) => d.id)
}

export function formatCents(cents: number): string {
  return (cents / 100).toLocaleString(undefined, {
    style: 'currency',
    currency: 'USD',
    currencyDisplay: 'narrowSymbol',
  })
}
