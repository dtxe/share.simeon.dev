import type { ReactNode } from 'react'
import { beforeEach, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import userEvent from '@testing-library/user-event'
import { api } from '../lib/api'
import { ProfileDrawer } from './ProfileDrawer'

const state = vi.hoisted(() => ({
  me: { email: null, hasEmail: false, hasPasskey: false, passkeysEnabled: false, emailLinksEnabled: false },
  reset: vi.fn(), setStage: vi.fn(), invalidate: vi.fn().mockResolvedValue(undefined),
}))
vi.mock('../auth/useMe', () => ({ useMe: () => ({ data: state.me }), useInvalidateMe: () => state.invalidate }))
vi.mock('../auth/useAuthActions', () => ({ useAuthActions: () => ({
  stage: 'idle', reset: state.reset, setStage: state.setStage, passkeysSupported: false, busy: null,
}) }))
vi.mock('../lib/theme', () => ({ useThemePreference: () => ({ preference: 'system', setPreference: vi.fn() }) }))
// These tests cover policy/state, not Vaul's focus trap or animation. Real
// drawer behavior is exercised separately in the headed browser evidence.
vi.mock('vaul', () => ({ Drawer: {
  Root: ({ children, open }: { children: ReactNode; open: boolean }) => open ? children : null,
  Portal: ({ children }: { children: ReactNode }) => children,
  Content: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  Overlay: () => null,
  Title: ({ children }: { children: ReactNode }) => <h2>{children}</h2>,
  Description: ({ children }: { children: ReactNode }) => <p>{children}</p>,
} }))

beforeEach(() => { state.me.hasPasskey = false; state.me.passkeysEnabled = false; state.me.emailLinksEnabled = false })
function mount() {
  const client = new QueryClient()
  render(<QueryClientProvider client={client}><ProfileDrawer open onOpenChange={vi.fn()} /></QueryClientProvider>)
  return userEvent.setup()
}

it('requires explicit confirmation before ending an unrecoverable anonymous session', async () => {
  const logout = vi.spyOn(api, 'logout').mockResolvedValue(undefined)
  const user = mount()
  await user.click(screen.getByRole('button', { name: 'Log out' }))
  expect(logout).not.toHaveBeenCalled()
  expect(screen.getByRole('alert').textContent).toContain('may permanently lose access')
  await user.click(screen.getByRole('button', { name: 'Log out anyway' }))
  await waitFor(() => expect(logout).toHaveBeenCalledTimes(1))
})

it('lets users cancel or choose recovery without logging out', async () => {
  const logout = vi.spyOn(api, 'logout').mockResolvedValue(undefined)
  const user = mount()
  await user.click(screen.getByRole('button', { name: 'Log out' }))
  await user.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(screen.queryByRole('alert')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Log out' }))
  await user.click(screen.getByRole('button', { name: 'Add email first' }))
  expect(state.setStage).toHaveBeenCalledWith('email')
  expect(logout).not.toHaveBeenCalled()
})

it('recognizes an enabled stored passkey as recovery', async () => {
  state.me.hasPasskey = true
  state.me.passkeysEnabled = true
  const logout = vi.spyOn(api, 'logout').mockResolvedValue(undefined)
  const user = mount()
  await user.click(screen.getByRole('button', { name: 'Log out' }))
  await waitFor(() => expect(logout).toHaveBeenCalledTimes(1))
  expect(screen.queryByText(/No email or passkey is linked/)).toBeNull()
})

it('warns accurately when a stored passkey cannot currently be used to sign in', async () => {
  state.me.hasPasskey = true
  const logout = vi.spyOn(api, 'logout').mockResolvedValue(undefined)
  const user = mount()
  await user.click(screen.getByRole('button', { name: 'Log out' }))
  expect(screen.getByRole('alert').textContent).toContain('Passkey sign-in is currently disabled')
  expect(screen.getByRole('alert').textContent).not.toContain('No email or passkey is linked')
  expect(logout).not.toHaveBeenCalled()
})

it('preserves email-link sign-in alongside code recovery and protected logout', async () => {
  state.me.emailLinksEnabled = true
  const logout = vi.spyOn(api, 'logout').mockResolvedValue(undefined)
  const user = mount()
  expect(screen.getByRole('button', { name: 'Add email with a code' })).toBeTruthy()
  expect(screen.getByRole('button', { name: 'Sign in with an email link' })).toBeTruthy()
  await user.click(screen.getByRole('button', { name: 'Log out' }))
  expect(screen.getByRole('alert').textContent).toContain('may permanently lose access')
  expect(screen.getByRole('button', { name: 'Sign in with an email link' })).toBeTruthy()
  expect(logout).not.toHaveBeenCalled()
})
