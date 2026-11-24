import assert from 'node:assert/strict'
import { test } from 'node:test'
import { decodeSoftwareText, isMarkdownName, softwareEditMaxBytes } from './softwareText.js'

test('markdown names are .md only', () => {
  assert.equal(isMarkdownName('notes.md'), true)
  assert.equal(isMarkdownName('Notes.MD'), true)
  assert.equal(isMarkdownName('readme.markdown'), false)
  assert.equal(isMarkdownName('image.bin'), false)
  assert.equal(isMarkdownName(''), false)
})

test('utf-8 text decodes and empty files are text', () => {
  const hello = new TextEncoder().encode('hello\n')
  assert.deepEqual(decodeSoftwareText(hello, hello.length), { ok: true, text: 'hello\n' })
  assert.deepEqual(decodeSoftwareText(new Uint8Array(), 0), { ok: true, text: '' })
})

test('nul bytes and invalid utf-8 are not text', () => {
  assert.equal(decodeSoftwareText(Uint8Array.of(0x68, 0x00, 0x69), 3).ok, false)
  assert.equal(decodeSoftwareText(Uint8Array.of(0xff, 0xfe), 2).error, 'This file is not text.')
})

test('files over the edit cap are refused from the size header or the body', () => {
  const small = new TextEncoder().encode('x')
  assert.equal(decodeSoftwareText(small, softwareEditMaxBytes + 1).ok, false)
  const big = new Uint8Array(softwareEditMaxBytes + 1)
  big.fill(0x61)
  assert.match(decodeSoftwareText(big).error, /too large/)
})
