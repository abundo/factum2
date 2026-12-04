// Browser name ordering. An empty profile tag follows the runtime language
// (the browser's language in the GUI). localeCompare rejects an empty string,
// so a blank tag is passed as undefined.

const collatorOptions = { numeric: true, sensitivity: 'base' }

let readSortLocale = () => ''

export function bindSortLocale(reader) {
  readSortLocale = typeof reader === 'function' ? reader : () => ''
}

export function currentSortLocale() {
  const raw = readSortLocale()
  const tag = typeof raw === 'string' ? raw.trim() : ''
  return tag || undefined
}

export function compareText(a, b) {
  return String(a ?? '').localeCompare(String(b ?? ''), currentSortLocale(), collatorOptions)
}

// Default column sort for UTable. Numbers, booleans, and dates stay in
// their own order. Everything else uses the profile language, with
// numeric: true so Ethernet2 stays before Ethernet10.
export function localeSortingFn(rowA, rowB, columnId) {
  return compareValues(rowA.getValue(columnId), rowB.getValue(columnId))
}

export function compareValues(a, b) {
  const aEmpty = a == null || a === ''
  const bEmpty = b == null || b === ''
  if (aEmpty || bEmpty) {
    if (aEmpty && bEmpty) return 0
    return aEmpty ? -1 : 1
  }
  if (typeof a === 'number' && typeof b === 'number') {
    if (a === b) return 0
    return a > b ? 1 : -1
  }
  if (typeof a === 'boolean' && typeof b === 'boolean') {
    if (a === b) return 0
    return a ? 1 : -1
  }
  if (a instanceof Date && b instanceof Date) {
    return a.getTime() - b.getTime()
  }
  return compareText(a, b)
}

// Reka UI rejects an empty SelectItem value, so the profile control uses
// this token and the API stores "".
export const browserSortChoice = 'browser'

export function profileSortChoice(tag) {
  const value = typeof tag === 'string' ? tag.trim() : ''
  return value || browserSortChoice
}

export function storedSortLocale(choice) {
  if (!choice || choice === browserSortChoice) return ''
  return choice
}

export const sortLocaleChoices = [
  { label: 'Browser language', value: browserSortChoice },
  { label: 'Swedish', value: 'sv' },
  { label: 'English', value: 'en' },
  { label: 'Norwegian (Bokmål)', value: 'nb' },
  { label: 'Norwegian (Nynorsk)', value: 'nn' },
  { label: 'Danish', value: 'da' },
  { label: 'Finnish', value: 'fi' },
  { label: 'Icelandic', value: 'is' },
]
