import { useEffect, useMemo, useRef, useState } from 'react'

import {
  Button,
  MessageBar,
  MessageBarBody,
  MessageBarTitle,
  Spinner,
  makeStyles,
  tokens,
} from '@fluentui/react-components'
import {
  ArrowClockwiseRegular,
  DeleteRegular,
  HistoryRegular,
} from '@fluentui/react-icons'

import { api, getErrorMessage } from '../api/client'
import type { SelectionSummary } from '../api/types'
import { EmptyState } from '../components/EmptyState'
import { PageHeader } from '../components/PageHeader'
import { SelectionDetail } from '../components/selections/SelectionDetail'
import { SelectionHistoryList } from '../components/selections/SelectionHistoryList'
import { LiveSelection } from '../components/selections/LiveSelection'
import { useRemoteData } from '../hooks/useRemoteData'
import '../styles/selections.css'

const useStyles = makeStyles({
  page: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalL,
  },
  errorRow: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalM,
  },
  errorBar: {
    flex: '1 1 320px',
  },
  center: {
    display: 'flex',
    justifyContent: 'center',
    padding: `${tokens.spacingVerticalXXL} 0`,
  },
})

/** 按创建时间倒序排列；后端已倒序，这里再做一次防御性排序。 */
function sortByCreatedAtDesc(items: SelectionSummary[]): SelectionSummary[] {
  return [...items].sort((first, second) => {
    const diff = Date.parse(second.createdAt) - Date.parse(first.createdAt)
    return Number.isNaN(diff) ? 0 : diff
  })
}

interface SelectionsPageProps {
  active: boolean
}

export function SelectionsPage({ active }: SelectionsPageProps) {
  const classes = useStyles()
  const { data, error, loading, reload, setData } = useRemoteData(api.selections.list)
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [clearing, setClearing] = useState(false)
  const [clearError, setClearError] = useState<string | null>(null)
  const wasActive = useRef(active)
  if (!active && clearError) setClearError(null)

  const summaries = useMemo(() => sortByCreatedAtDesc(data ?? []), [data])
  // 选中项可能被清空或刷新后不存在，此时回退到最新一条。
  const resolvedSelectedId = useMemo(() => {
    if (summaries.some((item) => item.id === selectedId)) {
      return selectedId
    }
    return summaries[0]?.id ?? null
  }, [summaries, selectedId])
  const hasSelections = summaries.length > 0

  // 页面切换导航时保持挂载：回到本页时重新拉取，避免看到过期历史。
  useEffect(() => {
    if (wasActive.current === active) {
      return
    }
    wasActive.current = active
    if (!active) {
      return
    }
    reload()
  }, [active, reload])

  const clearHistory = async () => {
    if (!window.confirm('确定清空全部优选历史记录？清空后无法恢复。')) {
      return
    }
    setClearing(true)
    setClearError(null)
    try {
      await api.selections.clear()
      setData([])
      setSelectedId(null)
      reload()
    } catch (clearFailure) {
      setClearError(getErrorMessage(clearFailure))
    } finally {
      setClearing(false)
    }
  }

  // 删除单条记录后直接从列表移除，选中项自动回退到最新一条。
  const handleDeleted = (id: string) => {
    setData((current) => current?.filter((item) => item.id !== id) ?? null)
  }

  return (
    <section className={classes.page}>
      <PageHeader
        title="优选结果"
        description="每次节点优选都会记录全部候选节点与各轮延迟，方便对比同批节点的质量变化。"
        actions={
          <>
            <Button
              appearance="secondary"
              icon={<ArrowClockwiseRegular aria-hidden="true" />}
              aria-label="刷新优选历史"
              disabled={loading}
              onClick={reload}
            >
              刷新
            </Button>
            <Button
              appearance="subtle"
              icon={<DeleteRegular aria-hidden="true" />}
              aria-label="清空优选历史"
              disabled={clearing || !hasSelections}
              onClick={() => void clearHistory()}
            >
              {clearing ? '正在清空…' : '清空历史'}
            </Button>
          </>
        }
      />

      {active && <LiveSelection onFinished={reload} />}
      {error ? (
        <div className={classes.errorRow}>
          <MessageBar intent="error" className={classes.errorBar}>
            <MessageBarBody>
              <MessageBarTitle>优选历史加载失败</MessageBarTitle>
              {error}
            </MessageBarBody>
          </MessageBar>
          <Button
            appearance="secondary"
            icon={<ArrowClockwiseRegular aria-hidden="true" />}
            onClick={reload}
          >
            重试
          </Button>
        </div>
      ) : null}

      {clearError ? (
        <MessageBar intent="error">
          <MessageBarBody>
            <MessageBarTitle>清空优选历史失败</MessageBarTitle>
            {clearError}
          </MessageBarBody>
        </MessageBar>
      ) : null}

      {loading && !data ? (
        <div className={classes.center}>
          <Spinner label="正在读取优选历史..." />
        </div>
      ) : hasSelections ? (
        <div className="selections-layout">
          <SelectionHistoryList
            items={summaries}
            selectedId={resolvedSelectedId}
            onSelect={setSelectedId}
          />
          <div className="selections-detail-pane">
            {resolvedSelectedId ? (
              <SelectionDetail
                key={resolvedSelectedId}
                selectionId={resolvedSelectedId}
                onDeleted={handleDeleted}
              />
            ) : null}
          </div>
        </div>
      ) : error ? null : (
        <EmptyState
          icon={<HistoryRegular aria-hidden="true" />}
          title="还没有优选记录"
          description="在「隧道管理」中启动绑定规则的隧道后，每次节点优选都会记录各轮延迟与最终节点，并显示在这里。"
        />
      )}
    </section>
  )
}
