import { useCallback, useState } from 'react'

import {
  Badge,
  Button,
  MessageBar,
  MessageBarBody,
  MessageBarTitle,
  Spinner,
  Text,
  makeStyles,
  tokens,
} from '@fluentui/react-components'
import {
  ArrowClockwiseRegular,
  ArrowDownloadRegular,
  DeleteRegular,
} from '@fluentui/react-icons'

import { api, getErrorMessage } from '../../api/client'
import type { SelectionRecord } from '../../api/types'
import { useRemoteData } from '../../hooks/useRemoteData'
import { formatDateTimeSeconds } from '../../utils/date'
import { SelectionProbeTable } from './SelectionProbeTable'
import { getSelectionSpeedProbeLabel, getSelectionStrategyLabel, groupProbes, probeStats } from './selectionMeta'

const useStyles = makeStyles({
  root: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalL,
    minWidth: 0,
  },
  summary: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalM,
    padding: `${tokens.spacingVerticalL} ${tokens.spacingHorizontalL}`,
    backgroundColor: tokens.colorNeutralBackground1,
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusXLarge,
  },
  summaryTop: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: tokens.spacingHorizontalM,
  },
  titleGroup: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalS,
    minWidth: 0,
  },
  tunnelName: {
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    whiteSpace: 'nowrap',
  },
  headerActions: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalXS,
  },
  facts: {
    display: 'grid',
    gridTemplateColumns: 'repeat(auto-fit, minmax(140px, 1fr))',
    gap: tokens.spacingHorizontalS,
    margin: 0,
  },
  fact: {
    display: 'flex',
    flexDirection: 'column',
    gap: '2px',
    minWidth: 0,
    padding: `${tokens.spacingVerticalS} ${tokens.spacingHorizontalM}`,
    backgroundColor: tokens.colorNeutralBackground2,
    borderRadius: tokens.borderRadiusLarge,
  },
  factWide: {
    gridColumn: 'span 2',
    '@media (max-width: 480px)': {
      gridColumn: 'auto',
    },
  },
  factLabel: {
    color: tokens.colorNeutralForeground3,
    whiteSpace: 'nowrap',
  },
  factValue: {
    margin: 0,
    overflowWrap: 'anywhere',
  },
  factNumber: {
    margin: 0,
    fontVariantNumeric: 'tabular-nums',
  },
  chosenValue: {
    margin: 0,
    color: tokens.colorPaletteGreenForeground1,
    overflowWrap: 'anywhere',
  },
  missingValue: {
    margin: 0,
    color: tokens.colorPaletteRedForeground1,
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

/** 把隧道名等文本转换为安全的文件名片段。 */
function sanitizeFilePart(value: string): string {
  return (
    value
      .replace(/[\\/:*?"<>|\s]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 60) || 'selection'
  )
}

/** 导出完整优选记录（包含全部候选与排除原因）为 JSON 文件。 */
function downloadSelectionRecord(record: SelectionRecord) {
  const stamp = record.createdAt
    .replace(/[:.]/g, '-')
    .replace('T', '_')
    .replace('Z', '')
  const fileName = `优选结果_${stamp}_${sanitizeFilePart(record.tunnelName)}.json`
  const blob = new Blob([JSON.stringify(record, null, 2)], {
    type: 'application/json;charset=utf-8',
  })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = fileName
  document.body.append(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
}

interface SelectionDetailProps {
  selectionId: string
  /** 删除成功后通知列表页移除该条记录并切换到其他记录。 */
  onDeleted: (id: string) => void
}

/** 右侧优选详情：概要信息、失败原因、导出/删除与候选节点延迟表。 */
export function SelectionDetail({ selectionId, onDeleted }: SelectionDetailProps) {
  const classes = useStyles()
  const load = useCallback(() => api.selections.get(selectionId), [selectionId])
  const { data: record, error, loading, reload } = useRemoteData(load)
  const [deleting, setDeleting] = useState(false)
  const [deleteError, setDeleteError] = useState<string | null>(null)

  const deleteRecord = async () => {
    if (!record || deleting) {
      return
    }
    if (
      !window.confirm(
        `确定删除 ${formatDateTimeSeconds(record.createdAt)} 的「${record.tunnelName}」优选记录？删除后无法恢复。`,
      )
    ) {
      return
    }
    setDeleting(true)
    setDeleteError(null)
    try {
      await api.selections.remove(record.id)
      onDeleted(record.id)
    } catch (failure) {
      setDeleteError(getErrorMessage(failure))
      setDeleting(false)
    }
  }

  if (error) {
    return (
      <div className={classes.errorRow}>
        <MessageBar intent="error" className={classes.errorBar}>
          <MessageBarBody>
            <MessageBarTitle>优选详情加载失败</MessageBarTitle>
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
    )
  }

  if (loading && !record) {
    return (
      <div className={classes.center}>
        <Spinner label="正在读取优选详情..." />
      </div>
    )
  }

  if (!record) {
    return null
  }

  const stats = probeStats(groupProbes(record.probes))

  return (
    <div className={classes.root}>
      <section className={classes.summary} aria-label="优选概要">
        <div className={classes.summaryTop}>
          <div className={classes.titleGroup}>
            <Text
              as="h2"
              size={500}
              weight="semibold"
              className={classes.tunnelName}
            >
              {record.tunnelName}
            </Text>
            <Badge
              appearance="outline"
              color={record.strategy === 'speed' ? 'success' : 'informative'}
            >
              {getSelectionStrategyLabel(record.strategy)}
            </Badge>
            {record.strategy === 'speed' ? (
              <Badge appearance="outline" color="informative">
                {getSelectionSpeedProbeLabel(record.speedProbe)}
              </Badge>
            ) : null}
            <Badge
              appearance="tint"
              color={record.notified ? 'success' : 'informative'}
            >
              {record.notified ? '已推送' : '未推送'}
            </Badge>
          </div>
          <div className={classes.headerActions}>
            <Button
              size="small"
              appearance="secondary"
              icon={<ArrowDownloadRegular aria-hidden="true" />}
              aria-label="导出这条优选记录"
              onClick={() => downloadSelectionRecord(record)}
            >
              导出
            </Button>
            <Button
              size="small"
              appearance="subtle"
              icon={<DeleteRegular aria-hidden="true" />}
              aria-label="删除这条优选记录"
              disabled={deleting}
              onClick={() => void deleteRecord()}
            >
              {deleting ? '正在删除…' : '删除'}
            </Button>
          </div>
        </div>

        <dl className={classes.facts}>
          <div className={`${classes.fact} ${classes.factWide}`}>
            <dt>
              <Text size={100} className={classes.factLabel}>
                最终节点
              </Text>
            </dt>
            {record.chosenName ? (
              <dd className={classes.chosenValue}>
                <Text size={400} weight="semibold">
                  {record.chosenName}
                </Text>
              </dd>
            ) : (
              <dd className={classes.missingValue}>
                <Text size={400} weight="semibold">
                  未选出节点
                </Text>
              </dd>
            )}
          </div>
          <div className={classes.fact}>
            <dt>
              <Text size={100} className={classes.factLabel}>
                规则
              </Text>
            </dt>
            <dd className={classes.factValue}>
              <Text size={300}>{record.ruleName ?? '未绑定规则'}</Text>
            </dd>
          </div>
          <div className={classes.fact}>
            <dt>
              <Text size={100} className={classes.factLabel}>
                创建时间
              </Text>
            </dt>
            <dd className={classes.factNumber}>
              <Text size={300}>{formatDateTimeSeconds(record.createdAt)}</Text>
            </dd>
          </div>
          <div className={classes.fact}>
            <dt>
              <Text size={100} className={classes.factLabel}>
                候选
              </Text>
            </dt>
            <dd className={classes.factNumber}>
              <Text size={400} weight="semibold">
                {stats.total}
              </Text>
            </dd>
          </div>
          {record.strategy !== 'random' ? (
            <div className={classes.fact}>
              <dt>
                <Text size={100} className={classes.factLabel}>
                  测通
                </Text>
              </dt>
              <dd className={classes.factNumber}>
                <Text size={400} weight="semibold">
                  {stats.tested}
                </Text>
              </dd>
            </div>
          ) : null}
          <div className={classes.fact}>
            <dt>
              <Text size={100} className={classes.factLabel}>
                排除
              </Text>
            </dt>
            <dd className={classes.factNumber}>
              <Text size={400} weight="semibold">
                {stats.excluded}
              </Text>
            </dd>
          </div>
        </dl>

        {record.error ? (
          <MessageBar intent="error">
            <MessageBarBody>
              <MessageBarTitle>本次优选失败</MessageBarTitle>
              {record.error}
            </MessageBarBody>
          </MessageBar>
        ) : null}

        {deleteError ? (
          <MessageBar intent="error">
            <MessageBarBody>
              <MessageBarTitle>删除优选记录失败</MessageBarTitle>
              {deleteError}
            </MessageBarBody>
          </MessageBar>
        ) : null}
      </section>

      <SelectionProbeTable record={record} />
    </div>
  )
}
