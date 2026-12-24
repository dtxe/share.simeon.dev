import { useState } from 'react'
import { expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Section } from '../components/ui/Section'
import { TotalPaidSection } from './TotalPaidSection'

it('syncs a clean saved editor with newer server totals even while collapsed', async () => {
  const save = vi.fn().mockResolvedValue(undefined)
  function Harness({ paid }: { paid: number }) {
    const [open, setOpen] = useState(true)
    return <Section title="Total" open={open} onToggle={() => setOpen(!open)}>
      <TotalPaidSection subtotalCents={1000} totalPaidCents={paid} fromReceipt={false} onSave={save} />
    </Section>
  }
  const view = render(<Harness paid={1000} />)
  const user = userEvent.setup()
  const input = screen.getByLabelText('Total paid, including tax, fees and tip ($)') as HTMLInputElement
  await user.clear(input)
  await user.type(input, '12.00')
  fireEvent.blur(input)
  await waitFor(() => expect(save).toHaveBeenCalledExactlyOnceWith(1200))
  view.rerender(<Harness paid={1200} />)
  await user.click(screen.getByRole('button', { name: 'Total' }))
  view.rerender(<Harness paid={2000} />)
  await user.click(screen.getByRole('button', { name: 'Total' }))
  expect(input.value).toBe('20.00')
  fireEvent.blur(input)
  expect(save).toHaveBeenCalledTimes(1)
})

it('does not overwrite a newer total while there is a genuine unsaved conflict', async () => {
  const save = vi.fn().mockResolvedValue(undefined)
  const view = render(<TotalPaidSection subtotalCents={1000} totalPaidCents={1000} fromReceipt={false} onSave={save} />)
  const user = userEvent.setup()
  const input = screen.getByLabelText('Total paid, including tax, fees and tip ($)') as HTMLInputElement
  await user.clear(input)
  await user.type(input, '12.00')
  view.rerender(<TotalPaidSection subtotalCents={1000} totalPaidCents={2000} fromReceipt={false} onSave={save} />)
  fireEvent.blur(input)
  expect(screen.getByRole('alert').textContent).toContain('saved total changed')
  expect(save).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'Use updated total' }))
  expect(input.value).toBe('20.00')
  fireEvent.blur(input)
  expect(save).not.toHaveBeenCalled()
})

it('can explicitly discard an edit without blur starting an unwanted save', async () => {
  const save = vi.fn().mockResolvedValue(undefined)
  render(<TotalPaidSection subtotalCents={1000} totalPaidCents={1000} fromReceipt={false} onSave={save} />)
  const user = userEvent.setup()
  const input = screen.getByLabelText('Total paid, including tax, fees and tip ($)') as HTMLInputElement
  await user.clear(input)
  await user.type(input, '12.00')
  await user.click(screen.getByRole('button', { name: 'Use saved total' }))
  expect(input.value).toBe('10.00')
  expect(save).not.toHaveBeenCalled()
})

it('allows overwriting a conflict only through an explicit choice', async () => {
  const save = vi.fn().mockResolvedValue(undefined)
  const view = render(<TotalPaidSection subtotalCents={1000} totalPaidCents={1000} fromReceipt={false} onSave={save} />)
  const user = userEvent.setup()
  await user.clear(screen.getByLabelText('Total paid, including tax, fees and tip ($)'))
  await user.type(screen.getByLabelText('Total paid, including tax, fees and tip ($)'), '12.00')
  view.rerender(<TotalPaidSection subtotalCents={1000} totalPaidCents={2000} fromReceipt={false} onSave={save} />)
  await user.click(screen.getByRole('button', { name: 'Save my total instead' }))
  await waitFor(() => expect(save).toHaveBeenCalledExactlyOnceWith(1200))
})
