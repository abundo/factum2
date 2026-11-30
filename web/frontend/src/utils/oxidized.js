import { formatDateTime } from './datetime.js'

export function nodeKey(node) {
  return node?.full_name || node?.name || ''
}

// Oxidized stores FQDNs; factum device names are often the short hostname.
export function nodeMatches(node, want) {
  if (!want) {
    return false
  }
  if (nodeKey(node) === want || node.name === want || node.ip === want) {
    return true
  }
  const wantHost = String(want).split('/').pop()
  if (node.name === wantHost) {
    return true
  }
  return (node.name || '').split('.')[0] === wantHost.split('.')[0]
}

export function statusColor(status) {
  switch ((status ?? '').toLowerCase()) {
    case 'success':
      return 'success'
    case 'never':
      return 'neutral'
    case 'no_connection':
    case 'fail':
      return 'error'
    default:
      return 'warning'
  }
}

const STATUS_TEXT = {
  success: { label: 'Success', hint: '' },
  never: { label: 'Never', hint: 'Oxidized has not backed up this device yet.' },
  no_connection: {
    label: 'No connection',
    hint: 'Oxidized could not open a session to the device on the last attempt.',
  },
  fail: { label: 'Failed', hint: 'The last Oxidized backup failed.' },
  timelimit: {
    label: 'Time limit',
    hint: 'The last Oxidized backup was stopped because it ran too long.',
  },
}

export function statusLabel(status) {
  const key = String(status ?? '').toLowerCase()
  return STATUS_TEXT[key]?.label ?? (status || '')
}

export function statusHint(status) {
  const key = String(status ?? '').toLowerCase()
  return STATUS_TEXT[key]?.hint ?? ''
}

const FAILURE_COPY = {
  config: {
    missing: 'No stored configuration',
    failed: 'Could not load the configuration',
    missingBecause: 'so there is no backup to show.',
  },
  versions: {
    missing: 'No stored versions',
    failed: 'Could not load versions',
    missingBecause: 'so there is no version history to show.',
  },
  version: {
    missing: 'No stored version',
    failed: 'Could not load this version',
    missingBecause: 'so this version cannot be shown.',
  },
  diff: {
    missing: 'No diff available',
    failed: 'Could not load the diff',
    missingBecause: 'so there is no diff to show.',
  },
}

function tagText(html, tag) {
  const match = new RegExp(`<${tag}\\b[^>]*>([\\s\\S]*?)</${tag}>`, 'i').exec(html)
  if (!match) {
    return ''
  }
  return match[1]
    .replace(/<[^>]+>/g, ' ')
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/&amp;/g, '&')
    .replace(/\s+/g, ' ')
    .trim()
}

// Oxidized's Sinatra error page puts the exception class in <title> and the
// message in the first <h2>. The GUI used to show the page itself.
export function cleanOxidizedMessage(message) {
  if (!message) {
    return ''
  }
  let text = String(message)
  if (/<!doctype|<html|<title/i.test(text)) {
    const title = tagText(text, 'title')
    const detail = tagText(text, 'h2')
    const className = title.includes(' at ') ? title.slice(0, title.indexOf(' at ')).trim() : title
    const summary =
      [className, detail].filter(Boolean).join(': ') || 'Oxidized returned an HTML error page'
    text = text.replace(/<!doctype[\s\S]*$/i, summary).replace(/<html[\s\S]*$/i, summary)
  }
  return text
    .replace(/<[^>]+>/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
}

function technicalDetail(cleaned) {
  if (!cleaned) {
    return ''
  }
  const http = /HTTP (\d+):\s*(.*)$/i.exec(cleaned)
  if (!http) {
    return cleaned
  }
  const rest = http[2].trim()
  if (!rest || rest === '(empty body)') {
    return `Oxidized returned HTTP ${http[1]}.`
  }
  return `Oxidized returned HTTP ${http[1]} (${rest}).`
}

function joinParts(...parts) {
  return parts
    .map((part) => (part || '').trim())
    .filter(Boolean)
    .join(' ')
}

// Title plus a sentence for an Oxidized panel error. `status` is the node
// status from /nodes.json (no_connection, never, fail, …).
export function describeOxidizedFailure(status, message, kind = 'config') {
  const copy = FAILURE_COPY[kind] || FAILURE_COPY.config
  const cleaned = cleanOxidizedMessage(message)
  const key = String(status ?? '').toLowerCase()
  const technical = technicalDetail(cleaned)
  const hint = statusHint(status)

  if (key === 'no_connection' || key === 'never' || key === 'fail' || key === 'timelimit') {
    const why =
      key === 'no_connection'
        ? `Oxidized could not connect to this device on the last attempt, ${copy.missingBecause}`
        : hint
    return {
      title: key === 'fail' || key === 'timelimit' ? copy.failed : copy.missing,
      description: joinParts(why, technical && technical !== why ? technical : ''),
    }
  }
  if (/nil into string/i.test(cleaned)) {
    return {
      title: copy.missing,
      description: joinParts(
        `Oxidized has no configuration file for this device. The last backup failed before anything was saved.`,
        technical,
      ),
    }
  }
  return {
    title: copy.failed,
    description: cleaned,
  }
}

export function formatOxidizedTime(value) {
  if (!value || value === 'never') {
    return value === 'never' ? 'never' : '—'
  }
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) {
    return value
  }
  return formatDateTime(d)
}

// Local calendar day index. Avoids DST making a day 23 or 25 hours.
function localDayNumber(date) {
  return Math.floor(Date.UTC(date.getFullYear(), date.getMonth(), date.getDate()) / 86400000)
}

function plural(n, singular, pluralWord) {
  return `${n} ${n === 1 ? singular : pluralWord}`
}

// Age of an Oxidized backup. Under a year this is whole calendar days
// ("12 days"). At one year or more it is complete years plus leftover days
// ("1 year 12 days", "2 years 0 days").
export function formatOxidizedAge(value, now = new Date()) {
  if (!value || value === 'never') {
    return value === 'never' ? 'never' : '—'
  }
  const start = new Date(value)
  const end = new Date(now)
  if (Number.isNaN(start.getTime()) || Number.isNaN(end.getTime()) || end < start) {
    return Number.isNaN(start.getTime()) ? '—' : '0 days'
  }

  let years = end.getFullYear() - start.getFullYear()
  const anniversary = new Date(start.getTime())
  anniversary.setFullYear(start.getFullYear() + years)
  if (anniversary > end) {
    years -= 1
    anniversary.setFullYear(start.getFullYear() + years)
  }

  if (years >= 1) {
    const days = localDayNumber(end) - localDayNumber(anniversary)
    return `${plural(years, 'year', 'years')} ${plural(Math.max(0, days), 'day', 'days')}`
  }
  const days = localDayNumber(end) - localDayNumber(start)
  return plural(Math.max(0, days), 'day', 'days')
}

export function apiError(err, fallback) {
  return err.response?.data?.error ?? fallback
}
