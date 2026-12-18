import { useContext } from 'react'

import { ThemeContext } from './themeMode'
import type { ThemeContextValue } from './themeMode'

export function useThemeMode(): ThemeContextValue {
  const context = useContext(ThemeContext)

  if (!context) {
    throw new Error('useThemeMode 必须在 ThemeProvider 内使用')
  }

  return context
}
