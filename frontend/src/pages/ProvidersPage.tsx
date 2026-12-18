import { useState } from 'react'
import {
  Button,
  MessageBar,
  MessageBarBody,
  Spinner,
  makeStyles,
  tokens,
} from '@fluentui/react-components'
import { AddRegular, CloudRegular } from '@fluentui/react-icons'

import { api } from '../api/client'
import type { FrpProvider } from '../api/types'
import { EmptyState } from '../components/EmptyState'
import { PageHeader } from '../components/PageHeader'
import { AddProviderDialog } from '../components/providers/AddProviderDialog'
import { DeleteProviderDialog } from '../components/providers/DeleteProviderDialog'
import { ProviderAccountCard } from '../components/providers/ProviderAccountCard'
import { ProviderDetailView } from '../components/providers/ProviderDetailView'
import { useRemoteData } from '../hooks/useRemoteData'

// 卡片上的迷你趋势图需要每个账户的每日流量；概览页面使用同一个接口。
const TRAFFIC_OVERVIEW_DAYS = 7
const loadTrafficOverview = () => api.providers.trafficOverview(TRAFFIC_OVERVIEW_DAYS)

const useStyles = makeStyles({
  page: {
    display: 'grid',
    gap: tokens.spacingVerticalL,
  },
  cards: {
    display: 'grid',
    gridTemplateColumns: 'repeat(auto-fill, minmax(min(100%, 320px), 1fr))',
    gap: tokens.spacingHorizontalL,
    margin: 0,
    padding: 0,
    listStyle: 'none',
  },
})

export function ProvidersPage({ active }: { active: boolean }) {
  const classes = useStyles()
  const {
    data: accounts,
    error,
    loading,
    reload,
    setData,
  } = useRemoteData(api.providers.list)
  const { data: catalog } = useRemoteData(api.catalog.list)
  const trafficOverview = useRemoteData(loadTrafficOverview)
  const [addOpen, setAddOpen] = useState(false)
  const [detailProviderId, setDetailProviderId] = useState<string | null>(null)
  const [deleting, setDeleting] = useState<FrpProvider | null>(null)
  const account = accounts?.find((item) => item.id === detailProviderId)
  const trendByProvider = new Map(
    (trafficOverview.data?.accounts ?? []).map((entry) => [entry.providerId, entry]),
  )

  // 离开页面时收起本页弹窗；详情页选择保留，回到页面时继续显示。
  if (!active && (addOpen || deleting)) {
    setAddOpen(false)
    setDeleting(null)
  }

  const deleteDialog = active && deleting ? (
    <DeleteProviderDialog
      provider={deleting}
      onClose={() => setDeleting(null)}
      onDeleted={() => {
        const removedID = deleting.id
        setDeleting(null)
        setDetailProviderId((current) => (current === removedID ? null : current))
        setData((current) => current?.filter((item) => item.id !== removedID) ?? null)
        reload()
        trafficOverview.reload()
      }}
    />
  ) : null

  if (account) {
    return (
      <>
        <ProviderDetailView
          provider={account}
          onBack={() => {
            setDetailProviderId(null)
            reload()
            trafficOverview.reload()
          }}
          onRequestDelete={() => setDeleting(account)}
        />
        {deleteDialog}
      </>
    )
  }

  return (
    <section className={classes.page}>
      <PageHeader title="服务商账户" actions={
        <Button appearance="primary" icon={<AddRegular />} onClick={() => setAddOpen(true)}>添加账户</Button>
      } />
      {error && (
        <MessageBar intent="error">
          <MessageBarBody>{error}</MessageBarBody>
          <Button size="small" onClick={reload}>重试</Button>
        </MessageBar>
      )}
      {!accounts && loading && <Spinner label="正在读取账户" />}
      {accounts?.length === 0 && <EmptyState icon={<CloudRegular />} title="还没有服务商账户" />}
      {accounts && accounts.length > 0 && (
        <ul className={classes.cards}>
          {accounts.map((item) => (
            <ProviderAccountCard
              key={item.id}
              provider={item}
              kindName={catalog?.find((entry) => entry.kind === item.kind)?.name ?? item.kind}
              trend={trendByProvider.get(item.id)}
              onOpen={() => setDetailProviderId(item.id)}
              onRequestDelete={() => setDeleting(item)}
            />
          ))}
        </ul>
      )}
      {active && addOpen && (
        <AddProviderDialog
          open
          onClose={() => setAddOpen(false)}
          onAdded={() => {
            setAddOpen(false)
            reload()
            trafficOverview.reload()
          }}
        />
      )}
      {deleteDialog}
    </section>
  )
}
