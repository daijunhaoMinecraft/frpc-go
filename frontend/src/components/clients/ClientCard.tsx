import {
  Badge,
  Button,
  Link,
  ProgressBar,
  Spinner,
  Text,
  Tooltip,
  makeStyles,
  tokens,
} from '@fluentui/react-components'
import {
  ArrowDownloadRegular,
  ArrowSyncRegular,
  ArrowUpRegular,
  CopyRegular,
  DeleteRegular,
} from '@fluentui/react-icons'

import type { ClientProgress, ClientRelease, ClientRuntime } from '../../api/types'
import { formatBytes } from '../../utils/format'

export type ClientAction = 'install' | 'update' | 'remove'

export interface ReleaseState {
  data?: ClientRelease
  error?: string
  checking: boolean
}

const useStyles = makeStyles({
  card: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalM,
    minWidth: 0,
    padding: `${tokens.spacingVerticalL} ${tokens.spacingHorizontalL}`,
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusLarge,
    backgroundColor: tokens.colorNeutralBackground1,
    boxShadow: tokens.shadow2,
    transitionProperty: 'box-shadow, border',
    transitionDuration: tokens.durationNormal,
    ':hover': { border: `1px solid ${tokens.colorNeutralStroke1}`, boxShadow: tokens.shadow8 },
  },
  header: { display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: tokens.spacingHorizontalS },
  identity: { display: 'flex', flexDirection: 'column', gap: '2px', minWidth: 0 },
  sub: { color: tokens.colorNeutralForeground3, fontSize: tokens.fontSizeBase200 },
  name: { margin: 0 },
  badges: { display: 'flex', flexWrap: 'wrap', gap: tokens.spacingHorizontalXS, justifyContent: 'flex-end' },
  versions: {
    display: 'grid',
    gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
    gap: tokens.spacingHorizontalM,
    margin: 0,
    padding: `${tokens.spacingVerticalS} ${tokens.spacingHorizontalM}`,
    borderRadius: tokens.borderRadiusMedium,
    backgroundColor: tokens.colorNeutralBackground2,
  },
  field: { display: 'flex', flexDirection: 'column', gap: '1px', minWidth: 0 },
  label: { color: tokens.colorNeutralForeground3, fontSize: tokens.fontSizeBase200 },
  value: { margin: 0, fontSize: tokens.fontSizeBase200, fontWeight: tokens.fontWeightSemibold, overflowWrap: 'anywhere' },
  section: { display: 'flex', flexDirection: 'column', gap: tokens.spacingVerticalXS, minWidth: 0 },
  sectionTitle: { color: tokens.colorNeutralForeground2, fontSize: tokens.fontSizeBase200, fontWeight: tokens.fontWeightSemibold },
  urls: { display: 'flex', flexDirection: 'column', gap: '2px', margin: 0, padding: 0, listStyle: 'none' },
  url: { display: 'flex', alignItems: 'center', gap: tokens.spacingHorizontalXS, minWidth: 0 },
  urlLink: { flex: 1, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', fontSize: tokens.fontSizeBase200 },
  progressText: {
    display: 'flex',
    justifyContent: 'space-between',
    gap: tokens.spacingHorizontalS,
    color: tokens.colorNeutralForeground2,
    fontSize: tokens.fontSizeBase200,
  },
  error: { color: tokens.colorPaletteRedForeground1, fontSize: tokens.fontSizeBase200, overflowWrap: 'anywhere' },
  actions: { display: 'flex', alignItems: 'center', gap: tokens.spacingHorizontalS, marginTop: 'auto' },
  spacer: { flex: 1 },
})

const PHASE_LABEL: Record<ClientProgress['phase'], string> = {
  resolving: '正在获取下载清单',
  downloading: '正在下载',
  extracting: '正在解压',
}

interface ClientCardProps {
  client: ClientRuntime
  release: ReleaseState
  /** 当前卡片正在执行的操作（由本页发起）。 */
  pending: ClientAction | null
  /** 其他卡片有操作进行中时禁用按钮。 */
  locked: boolean
  error?: string
  onAction: (action: ClientAction) => void
  onCheck: () => void
}

function statusBadge(client: ClientRuntime) {
  if (client.running) return { text: '使用中', color: 'brand' as const }
  if (client.installed) return { text: '已安装', color: 'success' as const }
  if (client.supported) return { text: '未安装', color: 'subtle' as const }
  return { text: '平台暂不支持', color: 'danger' as const }
}

function ProgressView({ progress }: { progress?: ClientProgress }) {
  const classes = useStyles()
  const phase = progress?.phase ?? 'resolving'
  const total = progress?.total ?? 0
  const downloaded = progress?.downloaded ?? 0
  const ratio = phase === 'downloading' && total > 0 ? Math.min(downloaded / total, 1) : undefined
  const detail =
    phase === 'downloading'
      ? total > 0
        ? `${formatBytes(downloaded)} / ${formatBytes(total)} · ${Math.round((ratio ?? 0) * 100)}%`
        : formatBytes(downloaded)
      : ''
  return (
    <div className={classes.section} aria-live="polite">
      <div className={classes.progressText}>
        <span>{PHASE_LABEL[phase]}</span>
        <span>{detail}</span>
      </div>
      {/* 没有总大小或处于解析/解压阶段时显示不确定进度条。 */}
      <ProgressBar thickness="large" value={ratio} />
      {progress?.source && (
        <Text className={classes.sub} truncate wrap={false} title={progress.source}>
          来源：{progress.source}
        </Text>
      )}
    </div>
  )
}

export function ClientCard({ client, release, pending, locked, error, onAction, onCheck }: ClientCardProps) {
  const classes = useStyles()
  const badge = statusBadge(client)
  const latest = release.data
  const updateAvailable = Boolean(latest?.updateAvailable && client.installed)
  const downloading = Boolean(client.progress) || pending === 'install' || pending === 'update'
  const disabled = locked || pending !== null || downloading
  const urls = latest?.urls?.length ? latest.urls : client.downloadUrl ? [client.downloadUrl] : []

  return (
    <li className={classes.card}>
      <div className={classes.header}>
        <div className={classes.identity}>
          <Text className={classes.sub}>{client.binaryName}</Text>
          <Text as="h2" size={400} weight="semibold" className={classes.name}>{client.name}</Text>
        </div>
        <div className={classes.badges}>
          {updateAvailable && <Badge appearance="filled" color="warning">有新版本</Badge>}
          <Badge appearance="tint" color={badge.color}>{badge.text}</Badge>
        </div>
      </div>

      {client.supported && (
        <dl className={classes.versions}>
          <div className={classes.field}>
            <dt className={classes.label}>当前版本</dt>
            <dd className={classes.value}>{client.installed ? client.version || '未知' : '—'}</dd>
          </div>
          <div className={classes.field}>
            <dt className={classes.label}>最新版本</dt>
            <dd className={classes.value}>
              {release.checking ? <Spinner size="extra-tiny" /> : latest?.latestVersion || '—'}
            </dd>
          </div>
          {latest?.size ? (
            <div className={classes.field}>
              <dt className={classes.label}>文件大小</dt>
              <dd className={classes.value}>{formatBytes(latest.size)}</dd>
            </div>
          ) : null}
          {latest?.fileName ? (
            <div className={classes.field}>
              <dt className={classes.label}>文件名</dt>
              <dd className={classes.value}>{latest.fileName}</dd>
            </div>
          ) : null}
        </dl>
      )}

      {downloading && <ProgressView progress={client.progress} />}

      {!release.checking && urls.length > 0 && (
        <div className={classes.section}>
          <Text className={classes.sectionTitle}>{latest?.urls?.length ? '下载地址' : '上次安装地址'}</Text>
          <ul className={classes.urls}>
            {urls.map((url) => (
              <li className={classes.url} key={url}>
                <Link className={classes.urlLink} href={url} target="_blank" rel="noreferrer" title={url}>
                  {url}
                </Link>
                <Tooltip content="复制地址" relationship="label">
                  <Button
                    size="small"
                    appearance="subtle"
                    icon={<CopyRegular />}
                    onClick={() => void navigator.clipboard?.writeText(url)}
                  />
                </Tooltip>
              </li>
            ))}
          </ul>
        </div>
      )}

      {release.error && <Text className={classes.error}>检查更新失败：{release.error}</Text>}
      {error && <Text className={classes.error}>{error}</Text>}

      <div className={classes.actions}>
        {!client.installed ? (
          <Button
            appearance="primary"
            icon={<ArrowDownloadRegular />}
            disabled={disabled || !client.supported}
            onClick={() => onAction('install')}
          >
            {downloading ? '下载中…' : '下载'}
          </Button>
        ) : updateAvailable ? (
          <Tooltip content={client.running ? '请先停止 frpc' : `更新到 ${latest?.latestVersion}`} relationship="description">
            <Button
              appearance="primary"
              icon={<ArrowUpRegular />}
              disabled={disabled || client.running}
              onClick={() => onAction('update')}
            >
              {downloading ? '更新中…' : '更新'}
            </Button>
          </Tooltip>
        ) : null}
        <Button
          appearance="secondary"
          icon={<ArrowSyncRegular />}
          disabled={!client.supported || release.checking}
          onClick={onCheck}
        >
          {release.checking ? '检查中…' : '检查更新'}
        </Button>
        <span className={classes.spacer} />
        {client.installed && (
          <Tooltip content={client.running ? '使用中，无法删除' : '删除 frpc'} relationship="label">
            <Button
              appearance="subtle"
              icon={pending === 'remove' ? <Spinner size="tiny" /> : <DeleteRegular />}
              disabled={disabled || client.running}
              onClick={() => onAction('remove')}
            />
          </Tooltip>
        )}
      </div>
    </li>
  )
}
