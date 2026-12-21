import { useEffect, useState } from 'react'
import { Spinner } from '@fluentui/react-components'
import { api } from '../../api/client'
import type { SelectionProgress } from '../../api/types'
import { SelectionProbeTable } from './SelectionProbeTable'
import '../../styles/selections.css'

export function LiveSelection({ onFinished, deploying = false }: { onFinished?: () => void; deploying?: boolean }) {
  const [progress, setProgress] = useState<SelectionProgress | null>(null)
  const [disconnected, setDisconnected] = useState(false)
  useEffect(() => {
    const stream = api.selections.live()
    let version: number | undefined
    stream.addEventListener('progress', (event: MessageEvent<string>) => {
      const next = JSON.parse(event.data) as SelectionProgress
      setDisconnected(false)
      setProgress(next)
      if (!next.record && version !== undefined && version !== next.version) onFinished?.()
      version = next.version
    })
    stream.onerror = () => setDisconnected(true)
    return () => stream.close()
  }, [onFinished])

  const record = progress?.record
  if (disconnected) return <span role="status">实时优选连接中断，正在重连…</span>
  if (!record) return deploying ? <Spinner size="small" label="正在保存并部署隧道…" /> : null
  const method = record.speedProbe === 'ping' ? 'Ping' : 'TCPing'
  const round = Math.min(record.rounds, 1 + Math.min(...record.probes
    .filter((probe) => !probe.excluded && probe.address)
    .map((probe) => probe.latenciesMs?.length ?? 0)))
  const stage = progress.stage === 'collecting' ? '正在读取候选节点'
    : progress.stage === 'probing' ? `${method} 第 ${round} / ${record.rounds} 轮` : '正在部署隧道'
  return (
    <section className="selection-live" aria-label="实时优选">
      <div className="selection-live-heading" role="status">
        <Spinner size="tiny" />
        <strong>实时优选 · {record.tunnelName}</strong>
        <span>{record.ruleName || '自动选择'}</span>
        <span className="selection-live-stage">{stage}</span>
      </div>
      {record.probes.length > 0 && <SelectionProbeTable record={record} live probing={progress.stage === 'probing'} />}
    </section>
  )
}
