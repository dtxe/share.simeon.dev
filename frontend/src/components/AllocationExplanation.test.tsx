import { expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import { AllocationExplanation } from './AllocationExplanation'
import { splitReadiness } from '../lib/readiness'
import { formatDate } from '../lib/date'

it('keeps public guidance read-only and detailed help collapsed', () => {
  render(<AllocationExplanation publicView />)
  expect(screen.getByText(/Tax, fees, tip and discounts/)).toBeTruthy()
  expect(screen.queryByText(/Add payment instructions/)).toBeNull()
  expect(screen.getByText(/Ask the bill owner/)).toBeTruthy()
  expect(document.querySelector('details')?.open).toBe(false)
})

it('describes missing public data without telling recipients to edit it', () => {
  const result = { subtotalCents: 0, people: [], unassignedDishIds: [] }
  expect(splitReadiness(result, 1, 0, null, true).reason).toBe('The people sharing this bill have not been added yet.')
  expect(splitReadiness(result, 1, 1, null, true).reason).toBe('The bill owner has not entered the total paid yet.')
})

it('uses a named month and preserves receipt calendar dates', () => {
  const expected = new Date(2026, 10, 10, 12).toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' })
  expect(formatDate('2026-11-10T00:00:00Z', true)).toBe(expected)
})
