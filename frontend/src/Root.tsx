import { useEffect, useState } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { advanceIdentity } from './lib/identity'
import App from './App'

function newClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: 1, refetchOnWindowFocus: false } } })
}

export function Root() {
  const [client, setClient] = useState(newClient)
  useEffect(() => {
    const key = 'share:identity-changed'
    const channel = typeof BroadcastChannel === 'function' ? new BroadcastChannel(key) : null
    const reset = () => {
      void client.cancelQueries()
      client.clear()
      setClient(newClient())
    }
    // The cookie is shared across tabs. Signal only that the account changed,
    // never its identity or credentials. Do not rebroadcast incoming signals.
    const changed = () => {
      reset()
      if (channel) channel.postMessage('changed')
      else {
        try {
          localStorage.setItem(key, 'changed')
          localStorage.removeItem(key)
        } catch { /* Storage is unavailable in some restricted browsers. */ }
      }
    }
    const remote = () => {
      advanceIdentity()
      reset()
    }
    const storage = (event: StorageEvent) => {
      if (event.key === key && event.newValue === 'changed') remote()
    }
    if (channel) channel.onmessage = remote
    else window.addEventListener('storage', storage)
    const billChanged = () => { void client.invalidateQueries({ queryKey: ['tabs'] }) }
    window.addEventListener(key, changed)
    window.addEventListener('share:bill-changed', billChanged)
    return () => {
      channel?.close()
      window.removeEventListener('storage', storage)
      window.removeEventListener(key, changed)
      window.removeEventListener('share:bill-changed', billChanged)
    }
  }, [client])
  return <QueryClientProvider key={clientId(client)} client={client}><App key={clientId(client)} /></QueryClientProvider>
}

const ids = new WeakMap<QueryClient, number>()
let nextId = 0
function clientId(client: QueryClient) {
  if (!ids.has(client)) ids.set(client, ++nextId)
  return ids.get(client)
}
