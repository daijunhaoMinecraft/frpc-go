import { useCallback, useEffect, useState } from 'react'

import type { AppView } from '../navigation'
import { DEFAULT_VIEW, pathForView, viewFromPath } from '../navigation'

interface AppNavigation {
  view: AppView
  navigate: (next: AppView) => void
}

/**
 * 把当前页面同步到地址栏：切换页面时 pushState，刷新或前进后退时按路径恢复。
 * 首屏的根路径或未知路径会规范化为默认页地址。
 */
export function useAppNavigation(): AppNavigation {
  const [view, setView] = useState<AppView>(
    () => viewFromPath(window.location.pathname) ?? DEFAULT_VIEW,
  )

  useEffect(() => {
    if (viewFromPath(window.location.pathname) === null) {
      window.history.replaceState(null, '', pathForView(DEFAULT_VIEW))
    }
  }, [])

  useEffect(() => {
    const handlePopState = () => {
      const next = viewFromPath(window.location.pathname)
      if (next) setView(next)
    }

    window.addEventListener('popstate', handlePopState)
    return () => window.removeEventListener('popstate', handlePopState)
  }, [])

  const navigate = useCallback((next: AppView) => {
    const path = pathForView(next)
    if (window.location.pathname !== path) {
      window.history.pushState(null, '', path)
    }
    setView(next)
  }, [])

  return { view, navigate }
}
