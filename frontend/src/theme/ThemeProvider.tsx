import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'

import { api, getErrorMessage } from '../api/client'
import { THEME_STORAGE_KEY, ThemeContext } from './themeMode'
import type { ResolvedTheme, ThemeMode } from './themeMode'

const DARK_MEDIA_QUERY = '(prefers-color-scheme: dark)'

function getSystemTheme(): ResolvedTheme {
  if (typeof window === 'undefined') {
    return 'light'
  }

  return window.matchMedia(DARK_MEDIA_QUERY).matches ? 'dark' : 'light'
}

function readStoredMode(): ThemeMode {
  if (typeof window === 'undefined') {
    return 'system'
  }

  try {
    const stored = window.localStorage.getItem(THEME_STORAGE_KEY)

    if (stored === 'light' || stored === 'dark' || stored === 'system') {
      return stored
    }
  } catch {
    // localStorage 在隐私模式下可能不可用，此时回退到系统主题即可。
  }

  return 'system'
}

interface ThemeProviderProps {
  sync: boolean
  children: ReactNode
}

export function ThemeProvider({ children, sync }: ThemeProviderProps) {
  const [mode, setModeState] = useState<ThemeMode>(readStoredMode)
  const [systemTheme, setSystemTheme] = useState<ResolvedTheme>(getSystemTheme)
  const [saveError, setSaveError] = useState<string | null>(null)
  const changes = useRef(0)
  const saves = useRef(Promise.resolve())

  useEffect(() => {
    if (!sync) return
    let active = true
    void api.settings.get().then(({ theme }) => {
      if (active && changes.current === 0 && theme) setModeState(theme)
    }).catch(() => {
      // 后端不可用时以首屏本地缓存为准。
    })
    return () => { active = false }
  }, [sync])

  useEffect(() => {
    const mediaQuery = window.matchMedia(DARK_MEDIA_QUERY)

    const handleChange = (event: MediaQueryListEvent) => {
      setSystemTheme(event.matches ? 'dark' : 'light')
    }

    mediaQuery.addEventListener('change', handleChange)

    return () => mediaQuery.removeEventListener('change', handleChange)
  }, [])

  const resolvedTheme: ResolvedTheme = mode === 'system' ? systemTheme : mode

  useEffect(() => {
    try {
      window.localStorage.setItem(THEME_STORAGE_KEY, mode)
    } catch {
      // 存储失败不影响当前会话中的主题切换。
    }
  }, [mode])

  useEffect(() => {
    const root = document.documentElement

    root.dataset.theme = resolvedTheme
    root.style.setProperty('color-scheme', resolvedTheme)
  }, [resolvedTheme])

  const setMode = useCallback((nextMode: ThemeMode) => {
    const change = ++changes.current
    setModeState(nextMode)
    setSaveError(null)
    saves.current = saves.current.then(async () => {
      try {
        await api.settings.setTheme(nextMode)
      } catch (error) {
        if (change === changes.current) setSaveError(getErrorMessage(error))
      }
    })
  }, [])

  const value = useMemo(
    () => ({ mode, resolvedTheme, saveError, setMode }),
    [mode, resolvedTheme, saveError, setMode],
  )

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>
}
