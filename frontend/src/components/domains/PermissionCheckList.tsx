import {
  Badge,
  Text,
  makeStyles,
  mergeClasses,
  tokens,
} from '@fluentui/react-components'
import {
  CheckmarkCircleRegular,
  ErrorCircleRegular,
  QuestionCircleRegular,
  SubtractCircleRegular,
} from '@fluentui/react-icons'

import type {
  DomainPermissionReport,
  DomainPermissionStatus,
} from '../../api/types'
import { PERMISSION_STATUS_TEXT } from './permissionMeta'

const useStyles = makeStyles({
  list: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalS,
    margin: 0,
    padding: 0,
    listStyle: 'none',
  },
  row: {
    display: 'grid',
    gridTemplateColumns: 'auto minmax(0, 1fr) auto',
    alignItems: 'start',
    gap: tokens.spacingHorizontalS,
  },
  icon: {
    display: 'inline-flex',
    alignItems: 'center',
    fontSize: '16px',
    lineHeight: tokens.lineHeightBase300,
  },
  iconOk: {
    color: tokens.colorPaletteGreenForeground1,
  },
  iconFailed: {
    color: tokens.colorPaletteRedForeground1,
  },
  iconSkipped: {
    color: tokens.colorNeutralForeground3,
  },
  iconUnknown: {
    color: tokens.colorPaletteDarkOrangeForeground1,
  },
  body: {
    display: 'flex',
    flexDirection: 'column',
    gap: '1px',
    minWidth: 0,
  },
  label: {
    fontWeight: tokens.fontWeightSemibold,
  },
  title: {
    display: 'block',
    marginBottom: tokens.spacingVerticalXS,
  },
  message: {
    color: tokens.colorNeutralForeground3,
    overflowWrap: 'anywhere',
  },
})

const STATUS_CLASS: Record<
  DomainPermissionStatus,
  'iconOk' | 'iconFailed' | 'iconSkipped' | 'iconUnknown'
> = {
  ok: 'iconOk',
  failed: 'iconFailed',
  skipped: 'iconSkipped',
  unknown: 'iconUnknown',
}

function StatusIcon({ status }: { status: DomainPermissionStatus }) {
  switch (status) {
    case 'ok':
      return <CheckmarkCircleRegular aria-hidden="true" />
    case 'failed':
      return <ErrorCircleRegular aria-hidden="true" />
    case 'unknown':
      return <QuestionCircleRegular aria-hidden="true" />
    default:
      return <SubtractCircleRegular aria-hidden="true" />
  }
}

function statusColor(
  status: DomainPermissionStatus,
): 'success' | 'danger' | 'subtle' | 'warning' {
  switch (status) {
    case 'ok':
      return 'success'
    case 'failed':
      return 'danger'
    case 'unknown':
      return 'warning'
    default:
      return 'subtle'
  }
}

interface PermissionCheckListProps {
  report: DomainPermissionReport
  /** 列表标题，例如「权限检查」。 */
  title?: string
}

/** 逐项展示 DNS 服务商的权限检查结果。 */
export function PermissionCheckList({ report, title }: PermissionCheckListProps) {
  const classes = useStyles()

  return (
    <div>
      {title ? (
        <Text as="h3" size={200} weight="semibold" className={classes.title}>
          {title}
        </Text>
      ) : null}
      <ul className={classes.list}>
        {report.checks.map((check) => (
          <li key={check.id} className={classes.row}>
            <span
              className={mergeClasses(classes.icon, classes[STATUS_CLASS[check.status]])}
              title={PERMISSION_STATUS_TEXT[check.status]}
            >
              <StatusIcon status={check.status} />
            </span>
            <div className={classes.body}>
              <Text size={200} className={classes.label}>{check.label}</Text>
              {check.message ? (
                <Text size={200} className={classes.message}>{check.message}</Text>
              ) : null}
            </div>
            <Badge
              size="small"
              appearance="tint"
              color={statusColor(check.status)}
            >
              {PERMISSION_STATUS_TEXT[check.status]}
            </Badge>
          </li>
        ))}
      </ul>
    </div>
  )
}
