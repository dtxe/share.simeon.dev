// Cached outside React: StrictMode can invoke state initializers twice. Never
// persist this login secret in storage, query strings, or a React Query key.
let captured: string | undefined

export function captureEmailLinkToken(location: Pick<Location, 'hash' | 'pathname' | 'search'>, history: Pick<History, 'replaceState' | 'state'>): string {
  // A replacement link can arrive without reloading the document. Always
  // consume a fresh fragment before using the StrictMode-safe cached secret.
  if (location.hash) {
    const params = new URLSearchParams(location.hash.slice(1))
    captured = params.get('token') ?? ''
    history.replaceState(history.state, '', location.pathname + location.search)
  }
  return captured ?? ''
}

export function forgetEmailLinkToken() {
  captured = ''
}
