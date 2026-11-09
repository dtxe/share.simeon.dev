// While an editor is dirty, a same-URL history entry lets us intercept Back
// before wouter unmounts it. The original entry remains underneath the guard.
export function guardUnsavedHistory(win: Window, confirmDiscard: () => boolean): () => void {
  const marker = `share-unsaved-${Date.now()}-${Math.random()}`
  const pushGuard = () => win.history.pushState({ ...win.history.state, shareUnsavedGuard: marker }, '', win.location.href)
  // Reuse the same guard after React StrictMode's effect cleanup/replay.
  if (!win.history.state?.shareUnsavedGuard) pushGuard()
  let leaving = false
  const onPop = (event: PopStateEvent) => {
    if (leaving) return
    event.stopImmediatePropagation()
    if (confirmDiscard()) {
      leaving = true
      win.history.back()
    } else {
      pushGuard()
    }
  }
  win.addEventListener('popstate', onPop, true)
  return () => win.removeEventListener('popstate', onPop, true)
}
