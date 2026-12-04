import assert from 'node:assert/strict'
import { test } from 'node:test'
import { allocatedAncestorKeys, filterForestByVrf, kindLabel, sortPrefixNodes } from './ipamTree.js'

test('siblings are namespaces, then VRFs, then prefixes', () => {
  const sorted = sortPrefixNodes([
    { title: '10.2.0.0/16', type: 'allocated', data: { kind: 'allocated' } },
    { title: 'cust', type: 'vrf', data: { kind: 'vrf' } },
    { title: 'Netbox', type: 'namespace', data: { kind: 'namespace' } },
    { title: '10.1.0.0/16', type: 'allocated', data: { kind: 'allocated' } },
    { title: 'alpha', type: 'vrf', data: { kind: 'vrf' } },
  ])
  assert.deepEqual(
    sorted.map((n) => n.title),
    ['Netbox', 'alpha', 'cust', '10.1.0.0/16', '10.2.0.0/16'],
  )
})

test('ancestor keys stop at the allocated prefix', () => {
  const rows = [
    {
      key: 'ns:1',
      type: 'namespace',
      data: { kind: 'namespace' },
      children: [
        {
          key: 'pfx:24',
          type: 'allocated',
          data: { kind: 'allocated', prefix_id: 24 },
          children: [
            {
              key: 'pfx:130',
              type: 'allocated',
              data: { kind: 'allocated', prefix_id: 130 },
            },
          ],
        },
      ],
    },
    { key: 'vrf:2', type: 'vrf', data: { kind: 'vrf' } },
  ]
  assert.deepEqual(allocatedAncestorKeys(rows, 130), ['ns:1', 'pfx:24'])
  assert.deepEqual(allocatedAncestorKeys(rows, 24), ['ns:1'])
  assert.deepEqual(allocatedAncestorKeys(rows, 9), [])
})

test('kind labels name namespaces, VRFs, and prefixes', () => {
  assert.equal(kindLabel('namespace'), 'Namespace')
  assert.equal(kindLabel('vrf'), 'VRF')
  assert.equal(kindLabel('allocated'), 'Prefix')
})

test('a VRF filter keeps the namespace and that VRF', () => {
  const forest = [
    {
      title: 'Netbox',
      type: 'namespace',
      data: { kind: 'namespace' },
      children: [
        { title: '10.0.0.0/8', type: 'allocated', data: { kind: 'allocated' } },
        { title: 'cust', type: 'vrf', data: { kind: 'vrf', vrf_name: 'cust' } },
        { title: 'other', type: 'vrf', data: { kind: 'vrf', vrf_name: 'other' } },
      ],
    },
  ]
  const cust = filterForestByVrf(forest, 'cust')
  assert.equal(cust.length, 1)
  assert.deepEqual(
    cust[0].children.map((n) => n.title),
    ['cust'],
  )
  const def = filterForestByVrf(forest, '')
  assert.deepEqual(
    def[0].children.map((n) => n.title),
    ['10.0.0.0/8'],
  )
})
