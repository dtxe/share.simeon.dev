import { expect, it } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { AllocationExplanation } from './AllocationExplanation'
import { splitReadiness } from '../lib/readiness'
import { formatDate } from '../lib/date'

it('keeps calculation details available on demand', () => {
  render(<AllocationExplanation />)
  const summary = screen.getByText('How is this calculated?')
  const details = summary.closest('details')
  expect(details?.open).toBe(false)
  expect(details?.contains(screen.getByText(/Tax, fees, tip and discounts/))).toBe(true)
  fireEvent.click(summary)
  expect(details?.open).toBe(true)
  expect(details?.textContent).toContain('differ by a cent')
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
