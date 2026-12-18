import { useCallback, useEffect, useState } from 'react'
import type { Dispatch, SetStateAction } from 'react'

import { getErrorMessage } from '../api/client'

interface RemoteData<T> {
  data: T | null
  error: string | null
  loading: boolean
  reload: () => void
  setData: Dispatch<SetStateAction<T | null>>
}

/**
 * 对只读 GET 请求做最小化的加载状态管理。
 * loader 必须是稳定引用（页面模块顶层函数或 API client 方法）。
 * setData 用于在 PATCH 等局部更新后直接修正已加载的数据，避免整页重新加载。
 */
export function useRemoteData<T>(loader: () => Promise<T>, refreshInterval?: number): RemoteData<T> {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [revision, setRevision] = useState(0)

  const reload = useCallback(() => {
    setLoading(true)
    setError(null)
    setRevision((current) => current + 1)
  }, [])

  useEffect(() => {
    let active = true
    let timer: number | undefined

    async function load() {
      try {
        const nextData = await loader()
        if (active) {
          setData(nextData)
          setError(null)
        }
      } catch (nextError) {
        if (active) {
          setError(getErrorMessage(nextError))
        }
      } finally {
        if (active) {
          setLoading(false)
          if (refreshInterval) {
            timer = window.setTimeout(load, refreshInterval)
          }
        }
      }
    }

    void load()

    return () => {
      active = false
      window.clearTimeout(timer)
    }
  }, [loader, refreshInterval, revision])

  return { data, error, loading, reload, setData }
}
