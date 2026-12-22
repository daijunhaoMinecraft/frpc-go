import assert from 'node:assert/strict'
import test from 'node:test'
import { shouldPrompt } from '../src/hooks/updatePrompt.ts'

test('默认有新版时提醒，稍后再说仅对当前版本生效', () => {
  const status = { phase: 'idle', latest: '1.2.0', available: true, autoUpdate: false }
  assert.equal(shouldPrompt(status, '', false), true)
  assert.equal(shouldPrompt(status, '1.2.0', false), false)
  assert.equal(shouldPrompt(status, '1.1.0', false), true)
  assert.equal(shouldPrompt({ ...status, available: false }, '', true), false)
  assert.equal(shouldPrompt({ ...status, phase: 'checking' }, '', true), false)
})

test('自动更新不弹出确认，手动查看仍可打开', () => {
  const status = { phase: 'idle', latest: '1.2.0', available: true, autoUpdate: true }
  assert.equal(shouldPrompt(status, '', false), false)
  assert.equal(shouldPrompt(status, '', true), true)
})
