import { useEffect, useRef, useState } from 'react'

import {
  Button,
  Combobox,
  Dialog,
  DialogActions,
  DialogBody,
  DialogContent,
  DialogSurface,
  DialogTitle,
  Field,
  Input,
  MessageBar,
  MessageBarBody,
  MessageBarTitle,
  Option,
  Radio,
  RadioGroup,
  Spinner,
  Text,
  Textarea,
  makeStyles,
  tokens,
} from '@fluentui/react-components'
import { KeyRegular, OpenRegular } from '@fluentui/react-icons'

import { api, getErrorMessage } from '../../api/client'
import type {
  FrpProvider,
  ProviderAuthChallenge,
  ProviderAuthMethod,
} from '../../api/types'
import { useRemoteData } from '../../hooks/useRemoteData'

const useStyles = makeStyles({
  content: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalM,
  },
  flow: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalM,
    paddingTop: tokens.spacingVerticalM,
    borderTop: `1px solid ${tokens.colorNeutralStroke2}`,
  },
  modeGroup: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalXS,
  },
  section: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalS,
    padding: tokens.spacingVerticalM,
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusMedium,
    backgroundColor: tokens.colorNeutralBackground2,
  },
  actionsRow: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalS,
  },
  waitingRow: {
    display: 'flex',
    alignItems: 'center',
    gap: tokens.spacingHorizontalS,
  },
  hint: {
    color: tokens.colorNeutralForeground3,
  },
  credentialField: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalS,
  },
  providerSelect: {
    maxWidth: '360px',
  },
})

interface AddProviderDialogProps {
  open: boolean
  onClose: () => void
  onAdded: (provider: FrpProvider) => void
}

export function AddProviderDialog({
  open,
  onClose,
  onAdded,
}: AddProviderDialogProps) {
  const classes = useStyles()
  const catalog = useRemoteData(api.catalog.list)
  const [providerKind, setProviderKind] = useState('')
  const [methodID, setMethodID] = useState('')
  const [fieldValues, setFieldValues] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [challenge, setChallenge] = useState<ProviderAuthChallenge | null>(null)
  const onAddedRef = useRef(onAdded)

  useEffect(() => {
    onAddedRef.current = onAdded
  }, [onAdded])

  useEffect(() => {
    if (!open || !challenge) {
      return
    }

    let active = true
    let timer = 0

    const poll = async () => {
      try {
        const result = await api.auth.poll(challenge.requestId)
        if (!active) {
          return
        }
        if (result.status === 'authorized' && result.provider) {
          setChallenge(null)
          onAddedRef.current(result.provider)
          return
        }
        timer = window.setTimeout(() => void poll(), 5000)
      } catch (pollError) {
        if (active) {
          setError(getErrorMessage(pollError))
          setChallenge(null)
        }
      }
    }

    timer = window.setTimeout(() => void poll(), 5000)
    return () => {
      active = false
      window.clearTimeout(timer)
    }
  }, [open, challenge])

  const providerCatalog = catalog.data ?? []
  const selectedProvider = providerCatalog.find(
    (item) => item.kind === providerKind,
  )
  const selectedMethod: ProviderAuthMethod | undefined =
    selectedProvider?.authMethods.find((method) => method.id === methodID) ??
    selectedProvider?.authMethods[0]

  const cancelChallenge = () => {
    if (challenge) {
      void api.auth.cancel(challenge.requestId).catch(() => undefined)
    }
    setChallenge(null)
  }

  const handleClose = () => {
    cancelChallenge()
    setFieldValues({})
    setError(null)
    setBusy(false)
    onClose()
  }

  const handleProviderChange = (kind: string) => {
    cancelChallenge()
    setProviderKind(kind)
    setMethodID('')
    setFieldValues({})
    setError(null)
  }

  const handleMethodChange = (id: string) => {
    cancelChallenge()
    setMethodID(id)
    setFieldValues({})
    setError(null)
  }

  const startRemoteAuth = async () => {
    if (!selectedProvider || !selectedMethod) {
      return
    }
    const fields = selectedMethod.fields ?? []
    const missing = fields.find(
      (field) => field.required && !fieldValues[field.name]?.trim(),
    )
    if (missing) {
      setError(`请填写 ${missing.label}`)
      return
    }
    setBusy(true)
    setError(null)
    try {
      const nextChallenge = await api.auth.create(
        selectedProvider.kind,
        selectedMethod.id,
        fieldValues,
      )
      setChallenge(nextChallenge)
    } catch (authError) {
      setError(getErrorMessage(authError))
    } finally {
      setBusy(false)
    }
  }

  const submitCredentials = async () => {
    if (!selectedProvider || !selectedMethod) {
      return
    }
    const fields = selectedMethod.fields ?? []
    const missing = fields.find(
      (field) => field.required && !fieldValues[field.name]?.trim(),
    )
    if (missing) {
      setError(`请填写 ${missing.label}`)
      return
    }
    setBusy(true)
    setError(null)
    try {
      const provider = await api.providers.add({
        provider: selectedProvider.kind,
        authType: selectedMethod.id,
        credentials: fieldValues,
      })
      setFieldValues({})
      onAddedRef.current(provider)
    } catch (authError) {
      setError(getErrorMessage(authError))
    } finally {
      setBusy(false)
    }
  }

  const renderMethodFields = () =>
    (selectedMethod?.fields ?? []).map((field) => (
      <Field
        key={field.name}
        label={field.label}
        required={field.required}
        hint={
          field.secret
            ? '凭据只发送给 Go 后端内存，不会写入浏览器存储。'
            : undefined
        }
      >
        {field.secret ? (
          <Textarea
            rows={5}
            resize="vertical"
            placeholder={field.placeholder}
            value={fieldValues[field.name] ?? ''}
            onChange={(_, data) =>
              setFieldValues((current) => ({
                ...current,
                [field.name]: data.value,
              }))
            }
          />
        ) : (
          <Input
            placeholder={field.placeholder}
            value={fieldValues[field.name] ?? ''}
            onChange={(_, data) =>
              setFieldValues((current) => ({
                ...current,
                [field.name]: data.value,
              }))
            }
          />
        )}
      </Field>
    ))

  return (
    <Dialog
      open={open}
      onOpenChange={(_, data) => {
        if (!data.open) {
          handleClose()
        }
      }}
    >
      <DialogSurface aria-describedby="add-provider-description">
        <DialogBody>
          <DialogTitle>添加服务商</DialogTitle>
          <DialogContent className={classes.content}>
            <Text id="add-provider-description" size={200} className={classes.hint}>
              选择 frp 服务商并登录。每个账号会生成一张独立的提供商卡片，可以添加多个不同账号。
            </Text>

            <Field label="服务商" required>
              {catalog.loading && !catalog.data ? (
                <Spinner size="tiny" label="正在读取服务商..." />
              ) : (
                <Combobox
                  className={classes.providerSelect}
                  freeform={false}
                  placeholder="选择要添加的服务商"
                  value={selectedProvider?.name ?? ''}
                  selectedOptions={selectedProvider ? [selectedProvider.kind] : []}
                  disabled={catalog.loading || providerCatalog.length === 0}
                  onOptionSelect={(_, data) => {
                    handleProviderChange(data.optionValue ?? '')
                  }}
                >
                  {providerCatalog.map((item) => (
                    <Option key={item.kind} value={item.kind}>
                      {item.name}
                    </Option>
                  ))}
                </Combobox>
              )}
            </Field>

            {catalog.error ? (
              <MessageBar intent="error">
                <MessageBarBody>
                  <MessageBarTitle>服务商列表读取失败</MessageBarTitle>
                  {catalog.error}
                </MessageBarBody>
              </MessageBar>
            ) : null}

            {!catalog.loading && providerCatalog.length === 0 ? (
              <MessageBar intent="warning">
                <MessageBarBody>后端没有注册任何服务商适配器。</MessageBarBody>
              </MessageBar>
            ) : null}

            {selectedProvider ? (
              <div className={classes.flow}>
                <RadioGroup
                  className={classes.modeGroup}
                  value={selectedMethod?.id ?? ''}
                  onChange={(_, data) => handleMethodChange(data.value)}
                >
                  {selectedProvider.authMethods.map((method) => (
                    <Radio key={method.id} value={method.id} label={method.label} />
                  ))}
                </RadioGroup>

                {error ? (
                  <MessageBar intent="error">
                    <MessageBarBody>
                      <MessageBarTitle>添加失败</MessageBarTitle>
                      {error}
                    </MessageBarBody>
                  </MessageBar>
                ) : null}

                {selectedMethod?.type === 'remote' ? (
                  <div className={classes.section}>
                    {challenge ? (
                      <>
                        <div className={classes.waitingRow}>
                          <Spinner size="tiny" />
                          <Text size={200}>等待你在浏览器中完成授权…</Text>
                        </div>
                        <Text size={200} className={classes.hint}>
                          {challenge.action.message ||
                            '授权请求 5 分钟内有效。授权完成后会自动添加账户。'}
                        </Text>
                        <div className={classes.actionsRow}>
                          {challenge.action.url ? (
                            <Button
                              as="a"
                              appearance="primary"
                              href={challenge.action.url}
                              target="_blank"
                              rel="noreferrer"
                              icon={<OpenRegular aria-hidden="true" />}
                            >
                              打开授权页面
                            </Button>
                          ) : null}
                          <Button
                            appearance="secondary"
                            onClick={() => {
                              cancelChallenge()
                            }}
                          >
                            取消等待
                          </Button>
                        </div>
                      </>
                    ) : (
                      <>
                        <Text size={200}>
                          {selectedMethod.description ||
                            '后端会创建授权请求，并在浏览器中完成登录。'}
                        </Text>
                        {renderMethodFields()}
                        <div className={classes.actionsRow}>
                          <Button
                            appearance="primary"
                            icon={<OpenRegular aria-hidden="true" />}
                            disabled={
                              busy ||
                              (selectedMethod.fields ?? []).some(
                                (field) =>
                                  field.required && !fieldValues[field.name]?.trim(),
                              )
                            }
                            onClick={() => void startRemoteAuth()}
                          >
                            {busy ? '正在创建授权请求…' : '开始浏览器授权'}
                          </Button>
                        </div>
                      </>
                    )}
                  </div>
                ) : null}

                {selectedMethod?.type === 'credentials' ? (
                  <div className={classes.credentialField}>
                    {selectedMethod.description ? (
                      <MessageBar intent="info">
                        <MessageBarBody>{selectedMethod.description}</MessageBarBody>
                      </MessageBar>
                    ) : null}
                    {renderMethodFields()}
                    <div className={classes.actionsRow}>
                      <Button
                        appearance="primary"
                        icon={<KeyRegular aria-hidden="true" />}
                        disabled={
                          busy ||
                          (selectedMethod.fields ?? []).some(
                            (field) =>
                              field.required && !fieldValues[field.name]?.trim(),
                          )
                        }
                        onClick={() => void submitCredentials()}
                      >
                        {busy ? '正在验证并添加…' : '验证并添加'}
                      </Button>
                    </div>
                  </div>
                ) : null}
              </div>
            ) : (
              <MessageBar intent="warning">
                <MessageBarBody>请先选择要添加的服务商。</MessageBarBody>
              </MessageBar>
            )}

            <Text size={100} className={classes.hint}>
              本项目使用 OpenFrp OPENAPI。此项目由社区开发，OpenFrp
              官方不负责除节点问题以外的技术支持。不同服务商的登录字段和启动方式由后端适配器定义。
            </Text>
          </DialogContent>
          <DialogActions>
            <Button appearance="secondary" onClick={handleClose}>
              取消
            </Button>
          </DialogActions>
        </DialogBody>
      </DialogSurface>
    </Dialog>
  )
}
