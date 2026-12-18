import { InfoRegular } from '@fluentui/react-icons'
import { version } from '../../../package.json'

export function AboutSettings() {
  return (
    <section className="settings-panel settings-about">
      <h2><InfoRegular />关于</h2>
      <div className="about-product">
        <img alt="" src="/favicon.svg" width="46" height="46" />
        <div><strong>frpc 控制台</strong><span>版本 {version}</span></div>
      </div>
      <dl>
        <div><dt>前端</dt><dd>React 19 · Fluent UI v9 · Vite 8</dd></div>
        <div><dt>后端</dt><dd>Go · Gin</dd></div>
        <div><dt>数据存储</dt><dd>SQLite</dd></div>
        <div><dt>默认路径</dt><dd><code>data/frpc-go.sqlite</code></dd></div>
      </dl>
      <p>本项目使用 OpenFrp OPENAPI。此项目由社区开发，OpenFrp 官方不负责除节点问题以外的技术支持。</p>
    </section>
  )
}
