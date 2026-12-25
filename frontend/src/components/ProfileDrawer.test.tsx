import type { ReactNode } from 'react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { act, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import userEvent from '@testing-library/user-event'
import { api, ApiError } from '../lib/api'
import { identityGeneration } from '../lib/identity'
import { Root } from '../Root'
import { agentTokens, type IssuedToken } from '../lib/agentTokens'
import { ProfileDrawer } from './ProfileDrawer'

const state = vi.hoisted(() => ({
  me: { agentEnabled: true, email: null, hasEmail: false, hasPasskey: false, passkeysEnabled: false, emailLinksEnabled: false },
  reset: vi.fn(), setStage: vi.fn(), invalidate: vi.fn().mockResolvedValue(undefined),
}))
vi.mock('../App', () => ({ default: () => <ProfileDrawer open onOpenChange={vi.fn()} /> }))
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

afterEach(() => vi.unstubAllGlobals())
beforeEach(() => {
  Object.assign(state.me, { hasEmail: false, hasPasskey: false, passkeysEnabled: false, emailLinksEnabled: false, agentEnabled: true })
})
function mount() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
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
  expect(instructions).toContain(window.location.origin + '/llms.txt')
  expect(instructions).toContain(window.location.origin + '/api/agent/v1/open_account')
  expect(instructions).toContain('"includeGuide":true')
  expect(instructions).toContain('list_bills')
  expect(instructions).toContain('one-time file picker link')
  expect(instructions).not.toContain(issued.token)
  await user.type(screen.getByLabelText('Token label'), 'Trip')
  await user.click(screen.getByText('Generate token'))
  expect(create).toHaveBeenCalledWith({ label: 'Trip', access: 'manage', lifetime: '1h', allowDelete: false })
  expect(document.activeElement).toBe(screen.getByRole('heading', { name: 'Copy your token now' }))
  vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValueOnce(new Error('Denied'))
  await user.click(screen.getByText('Copy token'))
  expect(screen.getByRole('status').textContent).toContain('copy it manually')
  expect(screen.getByDisplayValue(issued.token)).toBeTruthy()
  expect(JSON.stringify(client.getMutationCache().getAll().map(mutation => mutation.state))).not.toContain(issued.token)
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
  await user.click(await screen.findByRole('button', { name: 'Revoke Trip ending in nary' }))
  expect(revoke).not.toHaveBeenCalled()
  list.mockResolvedValue([{ ...issued.metadata, status: 'revoked' }])
  await user.click(screen.getByRole('button', { name: 'Confirm revoke Trip ending in nary' }))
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

it('announces successful revocation even if refreshing the token list fails', async () => {
  state.me.hasEmail = true
  state.me.agentEnabled = false
  const other = { ...issued.metadata, id: 'other-id', lastFour: 'abcd' }
  const list = vi.spyOn(agentTokens, 'list').mockResolvedValue([issued.metadata, other])
  vi.spyOn(agentTokens, 'revoke').mockResolvedValue(undefined)
  const user = mount()
  await user.click(screen.getByText('Agent access'))
  await user.click(await screen.findByRole('button', { name: 'Revoke Trip ending in nary' }))
  list.mockRejectedValue(new Error('offline'))
  await user.click(screen.getByRole('button', { name: 'Confirm revoke Trip ending in nary' }))
  expect((await screen.findByRole('alert')).textContent).toContain('Could not refresh')
  expect(screen.getByRole('status').textContent).toBe('Revoked Trip ending in nary.')
  expect(screen.getByText('revoked')).toBeTruthy()
  expect(screen.queryByRole('button', { name: /revoke Trip ending in nary/i })).toBeNull()
  expect(screen.getByRole('button', { name: 'Revoke Trip ending in abcd' })).toBeTruthy()
})

it('distinguishes rate limiting from a lost issuance response', async () => {
  state.me.hasEmail = true
  vi.spyOn(agentTokens, 'list').mockResolvedValue([])
  vi.spyOn(agentTokens, 'create').mockRejectedValue(new ApiError(429, 'too many requests'))
  const user = mount()
  await user.click(screen.getByText('Agent access'))
  await user.type(screen.getByLabelText('Token label'), 'Trip')
  await user.click(screen.getByText('Generate token'))
  expect(screen.getByRole('alert').textContent).toContain('10 tokens per hour')
})

it.each(['pagehide', 'other tab'])('clears displayed and pending secrets on %s', async event => {
  state.me.hasEmail = true
  vi.stubGlobal('BroadcastChannel', undefined)
  vi.spyOn(agentTokens, 'list').mockResolvedValue([])
  let resolve!: (value: IssuedToken) => void
  const pending = new Promise<IssuedToken>(finish => { resolve = finish })
  vi.spyOn(agentTokens, 'create').mockResolvedValueOnce(issued).mockReturnValueOnce(pending)
  const user = userEvent.setup()
  render(<Root />)
  for (const displayed of [true, false]) {
    await user.click(screen.getByText('Agent access'))
    await user.type(screen.getByLabelText('Token label'), 'Trip')
    await user.click(screen.getByText('Generate token'))
    if (displayed) expect(screen.getByDisplayValue(issued.token)).toBeTruthy()
    else expect(screen.getByText('Generating…')).toBeTruthy()
    const generation = identityGeneration()
    act(() => {
      if (event === 'pagehide') window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: true }))
      else window.dispatchEvent(new StorageEvent('storage', { key: 'share:identity-changed', newValue: 'changed' }))
    })
    if (event === 'other tab') expect(identityGeneration()).toBe(generation + 1)
    if (!displayed) await act(async () => { resolve(issued) })
    expect(screen.queryByDisplayValue(issued.token)).toBeNull()
    expect(screen.queryByText('Generating…')).toBeNull()
    expect(screen.getByText('Your account')).toBeTruthy()
  }
})
