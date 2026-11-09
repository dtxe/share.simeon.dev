import { StrictMode, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import './index.css'
import App from './App.tsx'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: { retry: 1, refetchOnWindowFocus: false },
  },
})

function Root() {
  const [identity, setIdentity] = useState(0)
  useEffect(() => {
    const changed = () => { void queryClient.cancelQueries(); queryClient.clear(); setIdentity(n => n + 1) }
    const billChanged = () => { void queryClient.invalidateQueries({ queryKey: ['tabs'] }) }
    window.addEventListener('share:identity-changed', changed)
    window.addEventListener('share:bill-changed', billChanged)
    return () => { window.removeEventListener('share:identity-changed', changed); window.removeEventListener('share:bill-changed', billChanged) }
  }, [])
  return <App key={identity} />
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <Root />
    </QueryClientProvider>
  </StrictMode>,
)
