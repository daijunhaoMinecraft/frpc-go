import assert from 'node:assert/strict'
import test from 'node:test'
import { accessibleViews, VIEW_PATHS, viewFromPath } from '../src/navigation.ts'

test('管理员可访问所有页面，普通作用域不能授予账户管理', () => {
  assert.deepEqual(accessibleViews({ admin: true, scopes: [] }), Object.keys(VIEW_PATHS))
  const allowed = accessibleViews({ admin: false, scopes: ['users', 'status', 'dashboard', 'bad'] })
  assert.deepEqual(allowed, ['dashboard', 'status'])
  assert.ok(!allowed.includes(viewFromPath('/settings')))
  assert.equal(viewFromPath('/users/'), 'users')
})
