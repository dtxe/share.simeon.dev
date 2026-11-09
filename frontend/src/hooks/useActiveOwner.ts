import { useLayoutEffect, useRef } from 'react'
import { identityGeneration, isOwnerActive } from '../lib/identity'

export function useActiveOwner() {
  const generation = useRef(identityGeneration()).current
  const mounted = useRef(true)
  useLayoutEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])
  return () => isOwnerActive(generation, mounted.current)
}
