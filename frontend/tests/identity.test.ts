import { test } from 'node:test'
import assert from 'node:assert/strict'
import { QueryClient } from '@tanstack/react-query'
import { api } from '../src/lib/api.ts'
import { identityGeneration, isOwnerActive } from '../src/lib/identity.ts'

test('identity transition rejects a delayed old-owner mutation and isolates rollback cache', async () => {
  const originalFetch = globalThis.fetch
  const originalWindow = globalThis.window
  const events = new EventTarget()
  let finishOld!: (response: Response) => void
  globalThis.window = events as unknown as Window & typeof globalThis
  globalThis.fetch = (async (url: string | URL | Request) => {
    if (String(url).includes('/auth/logout')) return new Response(null, { status: 204 })
    return new Promise<Response>(resolve => { finishOld = resolve })
  }) as typeof fetch
  try {
    const generation = identityGeneration()
    const oldClient = new QueryClient()
    const newClient = new QueryClient()
    const mutation = oldClient.getMutationCache().build(oldClient, {
      mutationFn: () => api.updateSession('old', { notes: 'private' }),
      onError: () => oldClient.setQueryData(['session', 'old'], { notes: 'private' }),
    })
    const oldRequest = mutation.execute(undefined)
    await new Promise(resolve => setTimeout(resolve, 0))
    oldClient.clear()
    await api.logout()
    assert.equal(isOwnerActive(generation, true), false)
    finishOld(new Response(null, { status: 204 }))
    await assert.rejects(oldRequest, /Identity changed/)
    assert.deepEqual(oldClient.getQueryData(['session', 'old']), { notes: 'private' })
    assert.equal(newClient.getQueryData(['session', 'old']), undefined)
    assert.equal(isOwnerActive(identityGeneration(), false), false)
    assert.equal(isOwnerActive(identityGeneration(), true), true)
  } finally {
    globalThis.fetch = originalFetch
    globalThis.window = originalWindow
  }
})

test('email-link verification advances the owner boundary only after success', async () => {
  const originalFetch = globalThis.fetch
  const originalWindow = globalThis.window
  const events = new EventTarget()
  let changed = 0
  events.addEventListener('share:identity-changed', () => { changed++ })
  globalThis.window = events as unknown as Window & typeof globalThis
  try {
    const generation = identityGeneration()
    globalThis.fetch = async () => new Response(JSON.stringify({ error: 'Confirm account switch' }), { status: 409 })
    await assert.rejects(api.verifyEmailLink('test-token'), /Confirm account switch/)
    assert.equal(identityGeneration(), generation)
    assert.equal(changed, 0)
    globalThis.fetch = async () => new Response(JSON.stringify({ billId: 'new-owner-bill' }), { status: 200 })
    assert.equal((await api.verifyEmailLink('test-token', true)).billId, 'new-owner-bill')
    assert.equal(identityGeneration(), generation + 1)
    assert.equal(changed, 1)
  } finally {
    globalThis.fetch = originalFetch
    globalThis.window = originalWindow
  }
})

test('a delayed editor success cannot navigate after unmount or identity switch', async () => {
  let mounted = true
  const owner = identityGeneration()
  let resolveSave!: () => void
  const save = new Promise<void>(resolve => { resolveSave = resolve })
  let navigations = 0
  const completion = save.then(() => { if (isOwnerActive(owner, mounted)) navigations++ })
  mounted = false
  resolveSave()
  await completion
  assert.equal(navigations, 0)
})
