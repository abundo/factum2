// Largest file the Software view/edit window will load. Bigger files stay
// on disk and are downloaded instead of pulled into the editor.
export const softwareEditMaxBytes = 2 * 1024 * 1024

export function isMarkdownName(name) {
  return /\.md$/i.test(name || '')
}

function tooLarge() {
  return { ok: false, error: 'This file is too large to edit. Download it instead.' }
}

function notText() {
  return { ok: false, error: 'This file is not text.' }
}

// Decode a storage content body. `size` is the X-Storage-Size header when
// the server sent one; a missing header means the buffer is the whole file.
export function decodeSoftwareText(buffer, size, maxBytes = softwareEditMaxBytes) {
  const bytes = buffer instanceof Uint8Array ? buffer : new Uint8Array(buffer ?? [])
  const headerSize = Number(size)
  const total = Number.isFinite(headerSize) && headerSize >= 0 ? headerSize : bytes.length
  if (total > maxBytes || bytes.length > maxBytes) return tooLarge()
  if (bytes.includes(0)) return notText()
  try {
    return { ok: true, text: new TextDecoder('utf-8', { fatal: true }).decode(bytes) }
  } catch {
    return notText()
  }
}
