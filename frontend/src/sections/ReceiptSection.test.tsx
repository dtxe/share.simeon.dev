import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ReceiptSection } from './ReceiptSection'
import { Section } from '../components/ui/Section'

function setup(onAddDish = vi.fn().mockResolvedValue(undefined)) {
  function Harness() {
    const [open, setOpen] = useState(true)
    return <Section title="Receipt & items" open={open} onToggle={() => setOpen(!open)}>
      <ReceiptSection hasReceipt={false} loading={false} receiptUrl={null} subtotalCents={0} dishes={[]}
        hasPortions={false} stage="idle" error={null} retryable={false} onUpload={vi.fn()}
        onAddDish={onAddDish} onUpdateDish={vi.fn()} onDeleteDish={vi.fn()}
        onDraftChange={vi.fn()} onDone={vi.fn()} />
    </Section>
  }
  render(<Harness />)
  return { user: userEvent.setup(), onAddDish }
}

async function fill(user: ReturnType<typeof userEvent.setup>) {
  await user.type(screen.getByLabelText('Item name'), 'Dumplings')
  await user.type(screen.getByLabelText('Price ($)'), '6.00')
}

describe('explicit manual entry', () => {
  it('does not save on blur; Enter submits and clears only after success', async () => {
    const { user, onAddDish } = setup()
    await fill(user)
    await user.tab()
    expect(onAddDish).not.toHaveBeenCalled()
    expect(screen.getByText('$0.00')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Discard pending item' })).toBeTruthy()
    await user.click(screen.getByLabelText('Price ($)'))
    await user.keyboard('{Enter}')
    await waitFor(() => expect(onAddDish).toHaveBeenCalledExactlyOnceWith({ name: 'Dumplings', unitPriceCents: 600 }))
    expect((screen.getByLabelText('Item name') as HTMLInputElement).value).toBe('')
    expect(screen.getByRole('button', { name: 'Receipt & items' }).getAttribute('aria-expanded')).toBe('true')
  })

  it('retains input and exposes the error on failed save', async () => {
    const { user, onAddDish } = setup(vi.fn().mockRejectedValue(new Error('Offline — try again.')))
    await fill(user)
    await user.click(screen.getByRole('button', { name: 'Add item' }))
    expect(await screen.findByRole('alert')).toHaveProperty('textContent', 'Could not add item. Check your connection and try again.')
    expect((screen.getByLabelText('Item name') as HTMLInputElement).value).toBe('Dumplings')
    expect((screen.getByLabelText('Price ($)') as HTMLInputElement).value).toBe('6.00')
    expect(onAddDish).toHaveBeenCalledTimes(1)
  })

  it('deduplicates submissions while awaiting the server', async () => {
    let resolve!: () => void
    const { user, onAddDish } = setup(vi.fn(() => new Promise<void>((done) => { resolve = done })))
    await fill(user)
    fireEvent.submit(screen.getByRole('form', { name: 'Add item' }))
    fireEvent.submit(screen.getByRole('form', { name: 'Add item' }))
    expect(onAddDish).toHaveBeenCalledTimes(1)
    resolve()
    await waitFor(() => expect((screen.getByLabelText('Item name') as HTMLInputElement).value).toBe(''))
  })

  it('retains an unsaved draft when a section is collapsed and reopened', async () => {
    const { user, onAddDish } = setup()
    await fill(user)
    await user.click(screen.getByRole('button', { name: 'Receipt & items' }))
    await user.click(screen.getByRole('button', { name: 'Receipt & items' }))
    expect((screen.getByLabelText('Item name') as HTMLInputElement).value).toBe('Dumplings')
    expect(onAddDish).not.toHaveBeenCalled()
  })

  it('rejects invalid prices instead of adding a free item', async () => {
    const { user, onAddDish } = setup()
    await user.type(screen.getByLabelText('Item name'), 'Dumplings')
    await user.type(screen.getByLabelText('Price ($)'), '6oops')
    await user.keyboard('{Enter}')
    expect(await screen.findByRole('alert')).toBeTruthy()
    expect(onAddDish).not.toHaveBeenCalled()
  })
})
