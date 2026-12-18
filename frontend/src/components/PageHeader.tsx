import type { ReactNode } from 'react'

import { Text, makeStyles, tokens } from '@fluentui/react-components'

const useStyles = makeStyles({
  root: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: tokens.spacingHorizontalM,
    marginBottom: tokens.spacingVerticalS,
  },
  heading: {
    display: 'flex',
    '& h1': { margin: 0 },
    minWidth: 0,
    overflowWrap: 'anywhere',
    flexDirection: 'column',
    gap: tokens.spacingVerticalXS,
  },
  description: {
    maxWidth: '72ch',
    color: tokens.colorNeutralForeground2,
  },
  actions: {
    display: 'flex',
    minWidth: 0,
    '& .fui-Button': { minHeight: '36px' },
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalS,
  },
})

interface PageHeaderProps {
  title: string
  description?: string
  actions?: ReactNode
}

export function PageHeader({ title, description, actions }: PageHeaderProps) {
  const classes = useStyles()

  return (
    <header className={classes.root}>
      <div className={classes.heading}>
        <Text as="h1" size={600} weight="bold">{title}</Text>
        {description && <Text size={300} className={classes.description}>{description}</Text>}
      </div>
      {actions ? <div className={classes.actions}>{actions}</div> : null}
    </header>
  )
}
