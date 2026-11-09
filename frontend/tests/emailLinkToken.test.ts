import { test } from 'node:test'
import assert from 'node:assert/strict'
import { captureEmailLinkToken, forgetEmailLinkToken } from '../src/auth/emailLinkToken.ts'

test('email-link token is removed from URL once and retained across StrictMode renders', () => {
  const location = { hash: '#token=secret-login-token', pathname: '/email-link', search: '' }
  const replacements: unknown[][] = []
  const history = { state: { key: 1 }, replaceState(...args: unknown[]) { replacements.push(args); location.hash = '' } }
  assert.equal(captureEmailLinkToken(location, history), 'secret-login-token')
  assert.deepEqual(replacements, [[history.state, '', '/email-link']])
  assert.equal(captureEmailLinkToken(location, history), 'secret-login-token')
  assert.equal(replacements.length, 1)
  forgetEmailLinkToken()
  assert.equal(captureEmailLinkToken(location, history), '')
})

test('a replacement fragment supersedes a cached expired token and is stripped', () => {
  forgetEmailLinkToken()
  const location = { hash: '#token=expired-token', pathname: '/email-link', search: '' }
  let replacements = 0
  const history = { state: null, replaceState() { replacements++; location.hash = '' } }
  assert.equal(captureEmailLinkToken(location, history), 'expired-token')
  location.hash = '#token=replacement-token'
  assert.equal(captureEmailLinkToken(location, history), 'replacement-token')
  assert.equal(location.hash, '')
  assert.equal(replacements, 2)
  assert.equal(captureEmailLinkToken(location, history), 'replacement-token')
  forgetEmailLinkToken()
})
