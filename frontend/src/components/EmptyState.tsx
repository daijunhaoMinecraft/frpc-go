import type { ReactElement, ReactNode } from 'react'

import { Text, makeStyles, tokens } from '@fluentui/react-components'

const useStyles = makeStyles({
  root: {
    display: 'flex',
    flexDirection: 'column',
    alignItems: 'center',
    justifyContent: 'center',
    gap: tokens.spacingVerticalS,
    padding: 'clamp(44px, 10vh, 96px) 20px',
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusLarge,
    backgroundColor: tokens.colorNeutralBackground1,
    textAlign: 'center',
  },
  icon: {
    display: 'inline-flex',
    alignItems: 'center',
    justifyContent: 'center',
    width: '64px',
    height: '64px',
    marginBottom: tokens.spacingVerticalM,
    borderRadius: '20px',
    backgroundColor: tokens.colorBrandBackground2,
    color: tokens.colorBrandForeground2,
    fontSize: '32px',
  },
  description: {
    maxWidth: '56ch',
    color: tokens.colorNeutralForeground3,
  },
  action: {
    marginTop: tokens.spacingVerticalS,
  },
})

interface EmptyStateProps {
  icon: ReactElement
  title: string
  description?: string
  action?: ReactNode
}

export function EmptyState({ icon, title, description, action }: EmptyStateProps) {
  const classes = useStyles()

  return (
    <div className={classes.root}>
      <span className={classes.icon} aria-hidden="true">
        {icon}
      </span>
      <Text as="h2" size={500} weight="semibold">
        {title}
      </Text>
      {description && <Text size={300} className={classes.description}>{description}</Text>}
      {action ? <div className={classes.action}>{action}</div> : null}
    </div>
  )
}
