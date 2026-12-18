import {
  DataUsageRegular,
  PaintBrushRegular,
  WindowConsoleRegular,
} from '@fluentui/react-icons'

import { PageHeader } from '../components/PageHeader'
import { AboutSettings } from '../components/settings/AboutSettings'
import { AppearanceSettings } from '../components/settings/AppearanceSettings'
import { RuntimeSettings } from '../components/settings/RuntimeSettings'
import { TrafficThresholdSettings } from '../components/settings/TrafficThresholdSettings'
import '../styles/settings.css'

export function SettingsPage() {
  return (
    <section className="settings-page">
      <PageHeader title="设置" />

      <div className="settings-layout">
        <div className="settings-controls">
          <section className="settings-panel">
            <h2><PaintBrushRegular />外观</h2>
            <AppearanceSettings />
          </section>
          <section className="settings-panel">
            <h2><WindowConsoleRegular />启动确认</h2>
            <RuntimeSettings />
          </section>
          <section className="settings-panel">
            <h2><DataUsageRegular />账户流量保护</h2>
            <TrafficThresholdSettings />
          </section>
        </div>
        <AboutSettings />
      </div>
    </section>
  )
}
