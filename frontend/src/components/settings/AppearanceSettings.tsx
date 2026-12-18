import { MessageBar, MessageBarBody } from '@fluentui/react-components'
import { DesktopRegular, WeatherMoonRegular, WeatherSunnyRegular } from '@fluentui/react-icons'

import { THEME_MODE_LABELS } from '../../theme/themeMode'
import { useThemeMode } from '../../theme/useThemeMode'

const options = [
  { value: 'system', icon: DesktopRegular },
  { value: 'light', icon: WeatherSunnyRegular },
  { value: 'dark', icon: WeatherMoonRegular },
] as const

function Preview({ dark }: { dark: boolean }) {
  return (
    <span className={dark ? 'theme-window dark' : 'theme-window'}>
      <span className="theme-sidebar"><i /><i /><i /></span>
      <span className="theme-main"><i /><i /><i /></span>
    </span>
  )
}

export function AppearanceSettings() {
  const { mode, saveError, setMode } = useThemeMode()
  return (
    <>
      <div role="radiogroup" aria-label="主题模式" className="theme-options">
        {options.map(({ value, icon: Icon }) => (
          <label key={value} className="theme-option">
            <span aria-hidden="true" className="theme-preview">
              <Preview dark={value === 'dark'} />
              {value === 'system' && <Preview dark />}
            </span>
            <span className="theme-label">
              <Icon aria-hidden="true" />
              {THEME_MODE_LABELS[value]}
              <input type="radio" name="theme" value={value} checked={mode === value}
                onChange={() => setMode(value)} />
            </span>
          </label>
        ))}
      </div>
      {saveError && (
        <MessageBar intent="error"><MessageBarBody>主题保存失败。{saveError}</MessageBarBody></MessageBar>
      )}
    </>
  )
}
