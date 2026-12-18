import type { ProcessStatus } from '../api/types'

type ProcessStatusListener = (status: ProcessStatus) => void

const listeners = new Set<ProcessStatusListener>()

/** 将启动接口返回的即时进程快照同步给全局通知监听，避免轮询间隔漏掉快速失败。 */
export function publishProcessStatus(status: ProcessStatus) {
  for (const listener of listeners) {
    listener(status)
  }
}

export function subscribeProcessStatus(listener: ProcessStatusListener): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}
