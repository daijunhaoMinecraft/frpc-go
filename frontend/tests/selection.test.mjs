import assert from 'node:assert/strict'
import test from 'node:test'
import { groupProbes, probeStats, sortProbeGroups } from '../src/components/selections/selectionMeta.ts'

function probe(providerId, nodeId, latenciesMs, options = {}) {
  return {
    providerId, providerName: providerId, providerKind: 'openfrp',
    nodeId, nodeName: nodeId, latenciesMs, chosen: false, ...options,
  }
}

test('按服务商和节点 ID 合并，部分账户被排除时保留节点', () => {
  const entries = [
    probe('a', '1', [1], { excluded: 'create_failed' }),
    probe('b', '1', [32, 18, 20]),
    probe('c', '1', [5, -1, 5]),
    probe('d', '1', [], { providerKind: 'sakurafrp', excluded: 'offline' }),
    probe('e', '1', [-1], { providerKind: 'sakurafrp', excluded: 'unreachable' }),
  ]
  const groups = groupProbes(entries)
  assert.deepEqual(probeStats(groups), { total: 2, tested: 1, excluded: 1 })
  assert.equal(groups[0].excludedAccounts, 1)
  assert.equal(groups[0].summary.providerId, 'c')
  assert.equal(groups[1].accounts.length, 2)
  const sorted = sortProbeGroups(groups, null, false)
  assert.deepEqual(sorted[0].accounts.map((item) => item.providerId), ['c', 'b', 'a'])
  assert.deepEqual(groups[0].accounts.map((item) => item.providerId), ['a', 'b', 'c'])
  entries[1].chosen = true
  assert.equal(groupProbes(entries)[0].summary.providerId, 'b')
})

test('默认按中位数升序，保留 0 ms，缺失测量与排除项排在最后', () => {
  const groups = groupProbes([
    probe('a', 'excluded', [1], { excluded: 'create_failed' }),
    probe('a', 'slow', [10, 100, 50]),
    probe('a', 'pending', []),
    probe('a', 'zero', [0]),
    probe('a', 'fast', [21, -1, 19]),
  ])
  const ids = (sort) => sortProbeGroups(groups, sort, false).map((group) => group.summary.nodeId)
  assert.deepEqual(ids(null), ['zero', 'fast', 'slow', 'pending', 'excluded'])
  assert.deepEqual(ids({ key: 'median', direction: 'descending' }), ['slow', 'fast', 'zero', 'pending', 'excluded'])
  assert.deepEqual(ids({ key: 'round:0', direction: 'ascending' }), ['zero', 'slow', 'fast', 'pending', 'excluded'])
})

test('历史记录缺少服务商类型时不合并未知账户，随机模式保留可用节点顺序', () => {
  const groups = groupProbes([
    probe('a', '1', [], { providerKind: undefined, excluded: 'offline' }),
    probe('c', '1', [], { providerKind: undefined }),
    probe('b', '1', [], { providerKind: undefined }),
  ])
  assert.deepEqual(sortProbeGroups(groups, null, true).map((g) => g.summary.providerId), ['c', 'b', 'a'])
})
