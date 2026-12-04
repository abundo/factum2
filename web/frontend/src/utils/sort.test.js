import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  bindSortLocale,
  browserSortChoice,
  compareText,
  compareValues,
  profileSortChoice,
  storedSortLocale,
} from './sort.js'

test('sv orders å, ä, ö after z', () => {
  bindSortLocale(() => 'sv')
  const sorted = ['Östra', 'Alma', 'Älvsjö', 'Zorro', 'Åkersberga'].sort(compareText)
  assert.deepEqual(sorted, ['Alma', 'Zorro', 'Åkersberga', 'Älvsjö', 'Östra'])
})

test('a blank tag compares with the runtime language and keeps digits in order', () => {
  bindSortLocale(() => '  ')
  assert.equal(compareText('A', 'a'), 0)
  assert.ok(compareText('Ethernet2', 'Ethernet10') < 0)
})

test('the profile control maps a blank tag to the browser choice', () => {
  assert.equal(profileSortChoice(''), browserSortChoice)
  assert.equal(profileSortChoice('sv'), 'sv')
  assert.equal(storedSortLocale(browserSortChoice), '')
  assert.equal(storedSortLocale('sv'), 'sv')
})

test('numbers and empty values sort ahead of their own kind', () => {
  bindSortLocale(() => '')
  assert.ok(compareValues(2, 10) < 0)
  assert.ok(compareValues(null, 'b') < 0)
  assert.ok(compareValues(false, true) < 0)
})
