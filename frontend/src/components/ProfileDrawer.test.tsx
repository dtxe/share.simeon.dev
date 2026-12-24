import type { ReactNode } from 'react'
import { beforeEach, expect, it, vi } from 'vitest'
import { act, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import userEvent from '@testing-library/user-event'
import { api } from '../lib/api'
import { agentTokens, type IssuedToken } from '../lib/agentTokens'
import { ProfileDrawer } from './ProfileDrawer'

const state = vi.hoisted(() => ({
  me: { agentEnabled: true, email: null, hasEmail: false, hasPasskey: false, passkeysEnabled: false, emailLinksEnabled: false },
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

beforeEach(() => {
  Object.assign(state.me, { hasEmail: false, hasPasskey: false, passkeysEnabled: false, emailLinksEnabled: false, agentEnabled: true })
})
function mount() {
  const client = new QueryClient()
  render(<QueryClientProvider client={client}><ProfileDrawer open onOpenChange={vi.fn()} /></QueryClientProvider>)
  return userEvent.setup()
}

it('requires explicit confirmation before ending an unrecoverable anonymous session', async () => {
  const logout = vi.spyOn(api, 'logout').mockResolvedValue(undefined)
  const user = mount()
  expect(screen.queryByRole('button', { name: 'Agent access' })).toBeNull()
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

const issued: IssuedToken = {
  token: 'share_agent_test-canary',
  metadata: {
    id: 'token-id', lastFour: 'nary', label: 'Trip', access: 'manage', allowDelete: false, status: 'active',
    createdAt: '2026-03-01T12:00:00Z', expiresAt: '2026-03-01T13:00:00Z', lastUsedAt: null,
  },
}

it('copies instructions separately, offers a selectable one-time token and clears it on close', async () => {
  state.me.hasEmail = true
  vi.spyOn(agentTokens, 'list').mockResolvedValue([issued.metadata])
  const create = vi.spyOn(agentTokens, 'create').mockResolvedValue(issued)
  const client = new QueryClient()
  const drawer = (open: boolean) => <QueryClientProvider client={client}><ProfileDrawer open={open} onOpenChange={vi.fn()} /></QueryClientProvider>
  const { rerender } = render(drawer(true))
  const user = userEvent.setup()
  await user.click(screen.getByText('Agent access'))
  await user.click(screen.getByText('Copy instructions'))
  const instructions = await navigator.clipboard.readText()
  expect(instructions).toContain(window.location.origin + '/agent.md')
  expect(instructions).toContain('list_bills')
  expect(instructions).not.toContain(issued.token)
  await user.type(screen.getByLabelText('Token label'), 'Trip')
  await user.click(screen.getByText('Generate token'))
  expect(create).toHaveBeenCalledWith({ label: 'Trip', access: 'manage', lifetime: '1h', allowDelete: false })
  vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValueOnce(new Error('Denied'))
  await user.click(screen.getByText('Copy token'))
  expect(screen.getByRole('status').textContent).toContain('copy it manually')
  expect(screen.getByDisplayValue(issued.token)).toBeTruthy()
  expect(client.getMutationCache().getAll()).toHaveLength(0)
  expect(JSON.stringify(client.getQueriesData({}))).not.toContain(issued.token)
  rerender(drawer(false))
  rerender(drawer(true))
  await user.click(screen.getByText('Agent access'))
  expect(screen.queryByDisplayValue(issued.token)).toBeNull()
  expect(screen.getByText(/Trip · …nary/)).toBeTruthy()
})

it('limits deletion to explicit management grants and keeps automation separate', async () => {
  state.me.hasPasskey = true
  vi.spyOn(agentTokens, 'list').mockResolvedValue([])
  const create = vi.spyOn(agentTokens, 'create').mockResolvedValue(issued)
  const user = mount()
  await user.click(screen.getByText('Agent access'))
  await user.type(screen.getByLabelText('Token label'), 'Backup')
  await user.click(screen.getByText('Private automation'))
  await user.click(screen.getByText('90 days'))
  await user.click(screen.getByLabelText('Allow deleting bills and Tabs'))
  await user.selectOptions(screen.getByRole('combobox'), 'read')
  expect(screen.queryByRole('checkbox')).toBeNull()
  await user.click(screen.getByText('Generate token'))
  expect(create).toHaveBeenCalledWith({ label: 'Backup', access: 'read', lifetime: '90d', allowDelete: false })
})

it('keeps confirmed revocation available for passkey accounts while agents are disabled', async () => {
  state.me.hasPasskey = true
  state.me.agentEnabled = false
  const list = vi.spyOn(agentTokens, 'list').mockResolvedValue([issued.metadata])
  const revoke = vi.spyOn(agentTokens, 'revoke').mockResolvedValue(undefined)
  const user = mount()
  await user.click(screen.getByText('Agent access'))
  expect(screen.queryByText('Generate token')).toBeNull()
  expect(screen.queryByText('Copy instructions')).toBeNull()
  await user.click(await screen.findByText('Revoke'))
  expect(revoke).not.toHaveBeenCalled()
  list.mockResolvedValue([{ ...issued.metadata, status: 'revoked' }])
  await user.click(screen.getByText('Confirm revoke'))
  expect(revoke).toHaveBeenCalledWith(issued.metadata.id)
  expect(await screen.findByText('revoked')).toBeTruthy()
})

it('discards a late issuance after leaving Agent access and logging out', async () => {
  state.me.hasEmail = true
  let resolve!: (value: IssuedToken) => void
  const pending = new Promise<IssuedToken>(finish => { resolve = finish })
  vi.spyOn(agentTokens, 'list').mockResolvedValue([])
  vi.spyOn(agentTokens, 'create').mockReturnValue(pending)
  vi.spyOn(api, 'logout').mockResolvedValue(undefined)
  const user = mount()
  await user.click(screen.getByText('Agent access'))
  await user.type(screen.getByLabelText('Token label'), 'Trip')
  await user.click(screen.getByText('Generate token'))
  await user.click(screen.getByLabelText('Back to your account'))
  await user.click(screen.getByText('Log out'))
  await user.click(screen.getByText('Agent access'))
  await act(async () => { resolve(issued) })
  expect(screen.queryByDisplayValue(issued.token)).toBeNull()
})
