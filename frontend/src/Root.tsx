import { useEffect, useState } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import App from './App'

function newClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: 1, refetchOnWindowFocus: false } } })
}

export function Root() {
  const [client, setClient] = useState(newClient)
  useEffect(() => {
    const changed = () => {
      void client.cancelQueries()
      client.clear()
      setClient(newClient())
    }
    const billChanged = () => { void client.invalidateQueries({ queryKey: ['tabs'] }) }
    window.addEventListener('share:identity-changed', changed)
    window.addEventListener('share:bill-changed', billChanged)
    return () => {
      window.removeEventListener('share:identity-changed', changed)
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
