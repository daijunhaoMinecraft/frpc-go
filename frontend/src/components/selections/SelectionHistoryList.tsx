import { Badge } from '@fluentui/react-components'

import type { SelectionSummary } from '../../api/types'
import { formatDateTimeSeconds } from '../../utils/date'
import { getSelectionSpeedProbeLabel, getSelectionStrategyLabel } from './selectionMeta'

interface SelectionHistoryListProps {
  items: SelectionSummary[]
  selectedId: string | null
  onSelect: (id: string) => void
}

/** 左侧优选历史时间列表，按时间倒序展示每次优选。 */
export function SelectionHistoryList({ items, selectedId, onSelect }: SelectionHistoryListProps) {
  return (
    <nav className="selections-history" aria-label="优选历史">
      <div className="selections-history-heading">
        <span>优选历史</span>
        <span>{items.length} 条</span>
      </div>
      <ul className="selections-history-list">
        {items.map((item) => {
          const selected = item.id === selectedId
          return (
            <li key={item.id}>
              <button
                type="button"
                className={selected ? 'selections-history-item is-active' : 'selections-history-item'}
                aria-current={selected ? 'true' : undefined}
                onClick={() => onSelect(item.id)}
              >
                <time className="selections-history-time" dateTime={item.createdAt}>
                  {formatDateTimeSeconds(item.createdAt)}
                </time>
                <span className="selections-history-tunnel" title={item.tunnelName}>
                  {item.tunnelName}
                </span>
                <span className="selections-history-badges">
                  <Badge
                    size="small"
                    appearance="outline"
                    color={item.strategy === 'speed' ? 'success' : 'informative'}
                  >
                    {getSelectionStrategyLabel(item.strategy)}
                    {item.strategy === 'speed'
                      ? ` · ${getSelectionSpeedProbeLabel(item.speedProbe)}`
                      : ''}
                  </Badge>
                  {item.error ? (
                    <Badge size="small" appearance="outline" color="danger">
                      失败
                    </Badge>
                  ) : null}
                  {!item.error && !item.chosenName ? (
                    <Badge size="small" appearance="outline" color="warning">
                      未选出节点
                    </Badge>
                  ) : null}
                </span>
                {item.chosenName ? (
                  <span className="selections-history-chosen" title={item.chosenName}>
                    最终：{item.chosenName}
                  </span>
                ) : null}
              </button>
            </li>
          )
        })}
      </ul>
    </nav>
  )
}
