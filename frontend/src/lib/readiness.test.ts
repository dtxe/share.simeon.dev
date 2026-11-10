import { expect, it } from 'vitest'
import { splitReadiness } from './readiness'
import type { BreakdownResult } from './api'

const complete: BreakdownResult = { subtotalCents: 100, people: [{ personId: 'alex', owedCents: 100 }], unassignedDishIds: [] }
it('requires a calculated, nonempty, reconciled split and an entered total', () => {
  expect(splitReadiness(complete, 1, 1, 100).canShare).toBe(true)
  for (const status of [
    splitReadiness(undefined, 1, 1, 100),
    splitReadiness(complete, 0, 1, 100),
    splitReadiness(complete, 1, 0, 100),
    splitReadiness(complete, 1, 1, null),
    splitReadiness(complete, 1, 1, 101),
    splitReadiness({ ...complete, unassignedDishIds: ['free'] }, 2, 1, 100),
  ]) expect(status.canShare).toBe(false)
  expect(splitReadiness({ ...complete, people: [{ personId: 'alex', owedCents: 0 }] }, 1, 1, 0).canShare).toBe(true)
})
it('shows the true unallocated amount for partial allocations', () => {
  expect(splitReadiness({ ...complete, people: [{ personId: 'alex', owedCents: 2200 }], unassignedDishIds: ['salad', 'dumplings'] }, 3, 3, 4400))
    .toEqual({ canShare: false, unallocatedCents: 2200, reason: '2 items are still unassigned.' })
})
