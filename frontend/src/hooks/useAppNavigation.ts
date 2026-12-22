import { useCallback, useEffect, useState } from 'react'
import type { AppView } from '../navigation'
import { DEFAULT_VIEW, pathForView, viewFromPath } from '../navigation'

export function useAppNavigation(allowed: AppView[]) {
  const fallback = allowed.includes(DEFAULT_VIEW) ? DEFAULT_VIEW : allowed[0]
  const [requested, setView] = useState(() => viewFromPath(window.location.pathname))
  const view = requested && allowed.includes(requested) ? requested : fallback

  useEffect(() => {
    const sync = () => {
      const target = viewFromPath(window.location.pathname)
      if (target && allowed.includes(target)) setView(target)
      else {
        window.history.replaceState(null, '', pathForView(fallback))
        setView(fallback)
      }
    }
    sync()
    window.addEventListener('popstate', sync)
    return () => window.removeEventListener('popstate', sync)
  }, [allowed, fallback])

  const navigate = useCallback((next: AppView) => {
    if (!allowed.includes(next)) return
    const path = pathForView(next)
    if (window.location.pathname !== path) window.history.pushState(null, '', path)
    setView(next)
  }, [allowed])

  return { view, navigate }
}
