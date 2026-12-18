import { createContext } from 'react'

/** 用户可以选择的外观模式。 */
export type ThemeMode = 'light' | 'dark' | 'system'

/** 实际应用到界面上的外观。 */
export type ResolvedTheme = 'light' | 'dark'

export interface ThemeContextValue {
  mode: ThemeMode
  resolvedTheme: ResolvedTheme
  saveError: string | null
  setMode: (mode: ThemeMode) => void
}

export const THEME_STORAGE_KEY = 'frpc-go.theme-mode'

export const THEME_MODE_LABELS: Record<ThemeMode, string> = {
  system: '跟随系统',
  light: '浅色模式',
  dark: '深色模式',
}

export const ThemeContext = createContext<ThemeContextValue | undefined>(undefined)
