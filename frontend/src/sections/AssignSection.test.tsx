import { expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AssignSection } from './AssignSection'
import fixture from '../../../backend/internal/split/testdata/preview.json'

it('shows fractions and contextual controls in both views with reconciled previews', async () => {
  const tc = fixture[0]
  const user = userEvent.setup()
  const people = tc.peopleIds.map((id, i) => ({ id, name: ['Alex', 'Blair', 'Casey'][i], sessionId: 'bill', sortOrder: i }))
  render(<AssignSection people={people} dishes={tc.dishes.map((d, i) => ({ ...d, name: ['Noodles', 'Salad', 'Dumplings'][i], source: 'manual', sessionId: 'bill', sortOrder: i }))}
    portions={tc.portions} totalForPreview={tc.totalPaidCents} onAdjust={vi.fn()} onSplitEvenly={vi.fn()} />)
  await user.click(screen.getByRole('button', { name: /Noodles/ }))
  expect(screen.getByRole('button', { name: "Increase Alex's shares of Noodles" })).toBeTruthy()
  expect(screen.getAllByText('1/2 shares · $9.00')).toHaveLength(2)
  await user.click(screen.getByRole('button', { name: 'By person' }))
  expect(screen.getByRole('button', { name: /Alex.*13.45/ })).toBeTruthy()
  expect(screen.queryByText('Items before tax, fees and tip')).toBeNull()
  await user.click(screen.getByRole('button', { name: /Casey/ }))
  expect(screen.getByText('Items before tax, fees and tip')).toBeTruthy()
  expect(screen.getByText('1/3 shares · $2.00')).toBeTruthy()
  expect(screen.getByText('1/1 shares · $12.00')).toBeTruthy()
  expect(screen.getByRole('button', { name: "Increase Casey's shares of Dumplings" })).toBeTruthy()
})
