import {
  DataUsageRegular,
  ArrowDownloadRegular,
  GlobeSearchRegular,
  PaintBrushRegular,
  WindowConsoleRegular,
} from '@fluentui/react-icons'

import { PageHeader } from '../components/PageHeader'
import type { AppUpdate } from '../hooks/useAppUpdate'
import { AppUpdateSettings } from '../components/settings/AppUpdateSettings'
import { AboutSettings } from '../components/settings/AboutSettings'
import { AppearanceSettings } from '../components/settings/AppearanceSettings'
import { DNSCheckSettings } from '../components/settings/DNSCheckSettings'
import { GitHubDownloadSettings } from '../components/settings/GitHubDownloadSettings'
import { RuntimeSettings } from '../components/settings/RuntimeSettings'
import { TrafficThresholdSettings } from '../components/settings/TrafficThresholdSettings'
import '../styles/settings.css'

export function SettingsPage({ update }: { update: AppUpdate }) {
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
            <h2><ArrowDownloadRegular />GitHub 下载</h2>
            <GitHubDownloadSettings />
          </section>
          <section className="settings-panel">
            <h2><GlobeSearchRegular />DNS 检查</h2>
            <DNSCheckSettings />
          </section>
          <section className="settings-panel">
            <h2><DataUsageRegular />节点调度与流量保护</h2>
            <TrafficThresholdSettings />
          </section>
        </div>
        <div className="settings-controls">
          <AppUpdateSettings update={update} />
          <AboutSettings />
        </div>
      </div>
    </section>
  )
}
