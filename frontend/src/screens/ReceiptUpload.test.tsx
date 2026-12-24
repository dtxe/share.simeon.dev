import { expect, it, vi } from 'vitest'
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import ReceiptUpload from './ReceiptUpload'

it('forgets the previous photo when the user opens a new single-use link', async () => {
  const first = 'up_' + 'a'.repeat(43)
  const next = 'up_' + 'b'.repeat(43)
  const user = userEvent.setup()
  const send = vi.spyOn(window, 'fetch').mockResolvedValue(Response.json({ state: 'ready' }))
  const original = location.href
  const url = window.URL
  vi.stubGlobal('URL', class extends url {
    static createObjectURL = () => 'blob:preview'
    static revokeObjectURL = () => {}
  })
  try {
    history.replaceState(null, '', '/receipt-upload#' + first)
    const { unmount } = render(<ReceiptUpload />)
    expect(location.hash).toBe('')
    await user.upload(screen.getByLabelText('Choose photo'), new File(['a'], 'a.jpg', { type: 'image/jpeg' }))
    expect(screen.getByRole('button', { name: 'Stage photo' })).toHaveProperty('disabled', false)
    act(() => {
      history.replaceState(null, '', '/receipt-upload#' + next)
      window.dispatchEvent(new HashChangeEvent('hashchange'))
    })
    expect(location.hash).toBe('')
    expect(screen.getByRole('button', { name: 'Stage photo' })).toHaveProperty('disabled', true)
    const file = new File(['b'], 'b.jpg', { type: 'image/jpeg' })
    await user.upload(screen.getByLabelText('Choose photo'), file)
    await user.click(screen.getByRole('button', { name: 'Stage photo' }))
    await screen.findByText('Photo staged')
    expect(send).toHaveBeenCalledExactlyOnceWith('/api/agent/v1/upload_receipt_file', {
      method: 'POST', credentials: 'omit', redirect: 'error', body: file,
      headers: { 'Content-Type': 'application/octet-stream', Authorization: 'Bearer ' + next },
    })
    unmount()
  } finally {
    history.replaceState(null, '', original)
    vi.unstubAllGlobals()
  }
})
