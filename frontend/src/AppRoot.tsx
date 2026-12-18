import {
  FluentProvider,
  createDarkTheme,
  createLightTheme,
} from '@fluentui/react-components'

import App from './App'
import { AppNotificationProvider } from './components/notifications/AppNotificationProvider'
import { TunnelStatusNotifier } from './components/notifications/TunnelStatusNotifier'
import { useThemeMode } from './theme/useThemeMode'

const blue = {
  10: '#06132d', 20: '#0f2044', 30: '#162f5f', 40: '#193b80',
  50: '#194599', 60: '#1f4eb1', 70: '#2457c9', 80: '#2962df',
  90: '#4478ed', 100: '#6090fa', 110: '#80a7ff', 120: '#99b8ff',
  130: '#b2caff', 140: '#cadaff', 150: '#dce7ff', 160: '#eaf1ff',
}
const shared = {
  fontFamilyBase: '"Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif',
  borderRadiusMedium: '8px',
  borderRadiusLarge: '12px',
  borderRadiusXLarge: '16px',
}
const lightTheme = {
  ...createLightTheme(blue),
  ...shared,
  colorNeutralBackground2: '#f5f7fb',
  colorNeutralForeground1: '#18243b',
  colorNeutralForeground2: '#41516a',
  colorNeutralForeground3: '#64738a',
  colorNeutralStroke1: '#c6d0df',
  colorNeutralStroke2: '#e0e6ef',
  colorNeutralStroke3: '#eaf0f7',
}
const darkTheme = {
  ...createDarkTheme(blue),
  ...shared,
  colorNeutralBackground1: '#1a2231',
  colorNeutralBackground2: '#111827',
  colorNeutralBackground3: '#232f44',
  colorNeutralForeground1: '#eef3ff',
  colorNeutralForeground2: '#c3cee0',
  colorNeutralForeground3: '#a2b0c8',
  colorNeutralStroke1: '#53617a',
  colorNeutralStroke2: '#313f56',
  colorNeutralStroke3: '#2b374e',
  colorBrandForeground1: blue[120],
  colorBrandForeground2: blue[130],
  colorBrandBackground: blue[80],
}

function AppRoot() {
  const { resolvedTheme } = useThemeMode()

  return (
    <FluentProvider
      className="app-theme-root"
      applyStylesToPortals={false}
      theme={resolvedTheme === 'dark' ? darkTheme : lightTheme}
    >
      <AppNotificationProvider>
        <TunnelStatusNotifier />
        <App />
      </AppNotificationProvider>
    </FluentProvider>
  )
}

export default AppRoot
