const INDEX = '__shareHistoryIndex'
type NavigationWindow = Window & { navigation?: { currentEntry?: { index: number } } }
type Guard = () => boolean
const trackers = new WeakMap<Window, { guard: Guard | null }>()

// Stamp entries as the SPA creates them. Unlike a sentinel this never pushes
// while an editor opens, so an existing forward branch remains intact.
export function installHistoryTracker(win: Window) {
  const existing = trackers.get(win)
  if (existing) return existing
  const history = win.history
  const nativeIndex = () => (win as NavigationWindow).navigation?.currentEntry?.index
  const stateIndex = (state: unknown) => typeof state === 'object' && state !== null && typeof (state as Record<string, unknown>)[INDEX] === 'number' ? (state as Record<string, number>)[INDEX] : undefined
  const withIndex = (state: unknown, index: number) => ({ ...(state && typeof state === 'object' ? state : {}), [INDEX]: index })
  let current = stateIndex(history.state) ?? nativeIndex() ?? 0
  const push = history.pushState.bind(history)
  const replace = history.replaceState.bind(history)
  replace(withIndex(history.state, current), '')
  history.pushState = (state, unused, url) => { current++; push(withIndex(state, current), unused, url) }
  history.replaceState = (state, unused, url) => { replace(withIndex(state, current), unused, url) }
  const tracker: { guard: Guard | null } = { guard: null }
  let restoring = false
  win.addEventListener('popstate', event => {
    if (restoring) { restoring = false; event.stopImmediatePropagation(); return }
    const destination = stateIndex(event.state) ?? nativeIndex()
    if (tracker.guard && destination !== undefined && destination !== current && !tracker.guard()) {
      event.stopImmediatePropagation()
      restoring = true
      history.go(current - destination)
      return
    }
    if (destination !== undefined) current = destination
  }, true)
  trackers.set(win, tracker)
  return tracker
}

export function guardUnsavedHistory(win: Window, confirmDiscard: () => boolean): () => void {
  const tracker = installHistoryTracker(win)
  tracker.guard = confirmDiscard
  return () => { if (tracker.guard === confirmDiscard) tracker.guard = null }
}
