<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useToast } from '@nuxt/ui/composables'
import { Wunderbaum } from 'wunderbaum'
import { useAuthStore } from '@/stores/auth'
import { getDevices } from '@/api/devices'
import {
  copySoftware,
  deleteSoftware,
  downloadSoftware,
  listSoftware,
  mkdirSoftware,
  moveSoftware,
  readSoftwareText,
  uploadSoftware,
} from '@/api/software'
import FormModal from '@/components/FormModal.vue'
import { compareText } from '@/utils/sort'
import { isMarkdownName } from '@/utils/softwareText'
import { useConfirm } from '@/composables/useConfirm'
import 'wunderbaum/dist/wunderbaum.css'
import '@/assets/wunderbaum-theme.css'

defineOptions({ name: 'SoftwarePage' })

const toast = useToast()
const authStore = useAuthStore()
const { confirmDelete } = useConfirm()
const canWrite = computed(() => authStore.canWrite)

const el = ref(null)
const selected = ref(null)
const loading = ref(true)
const error = ref(null)
const uploading = ref(false)
const downloading = ref(false)
const fileInput = ref(null)
const menu = ref({ open: false, x: 0, y: 0, node: null })
let tree
let onContextMenu
let onExpanderDown
let onExpanderUp
let expanderPress = null

const mkdirOpen = ref(false)
const mkdirName = ref('')
const mkdirSaving = ref(false)

const renameOpen = ref(false)
const renameFrom = ref('')
const renameTo = ref('')
const renameIsDir = ref(false)
const renameSaving = ref(false)
const deleting = ref(false)

const copyOpen = ref(false)
const copyFrom = ref('')
const copyDevice = ref(undefined)
const copyProtocol = ref('http')
const copyDest = ref('')
const copySaving = ref(false)
const devices = ref([])

const editOpen = ref(false)
const editForm = ref(null)
const editPath = ref('')
const editName = ref('')
const editText = ref('')
const editOriginal = ref('')
const editLoading = ref(false)
const editSaving = ref(false)
const editError = ref('')
const editMarkdown = ref(false)

const markdownToolbar = [
  [
    { kind: 'undo', icon: 'i-lucide-undo', tooltip: { text: 'Undo' } },
    { kind: 'redo', icon: 'i-lucide-redo', tooltip: { text: 'Redo' } },
  ],
  [
    {
      icon: 'i-lucide-heading',
      tooltip: { text: 'Headings' },
      content: { align: 'start' },
      items: [
        { kind: 'heading', level: 1, icon: 'i-lucide-heading-1', label: 'Heading 1' },
        { kind: 'heading', level: 2, icon: 'i-lucide-heading-2', label: 'Heading 2' },
        { kind: 'heading', level: 3, icon: 'i-lucide-heading-3', label: 'Heading 3' },
      ],
    },
    { kind: 'bulletList', icon: 'i-lucide-list', tooltip: { text: 'Bullet list' } },
    { kind: 'orderedList', icon: 'i-lucide-list-ordered', tooltip: { text: 'Numbered list' } },
    { kind: 'blockquote', icon: 'i-lucide-text-quote', tooltip: { text: 'Quote' } },
    { kind: 'codeBlock', icon: 'i-lucide-square-code', tooltip: { text: 'Code block' } },
  ],
  [
    { kind: 'mark', mark: 'bold', icon: 'i-lucide-bold', tooltip: { text: 'Bold' } },
    { kind: 'mark', mark: 'italic', icon: 'i-lucide-italic', tooltip: { text: 'Italic' } },
    {
      kind: 'mark',
      mark: 'strike',
      icon: 'i-lucide-strikethrough',
      tooltip: { text: 'Strikethrough' },
    },
    { kind: 'mark', mark: 'code', icon: 'i-lucide-code', tooltip: { text: 'Code' } },
    { kind: 'link', icon: 'i-lucide-link', tooltip: { text: 'Link' } },
  ],
]

const folderIcon =
  '<i class="wb-icon"><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/></svg></i>'
const folderOpenIcon =
  '<i class="wb-icon"><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="m6 14l1.5-2.9A2 2 0 0 1 9.24 10H20a2 2 0 0 1 1.94 2.5l-1.54 6a2 2 0 0 1-1.95 1.5H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h3.9a2 2 0 0 1 1.69.9l.81 1.2a2 2 0 0 0 1.67.9H18a2 2 0 0 1 2 2v2"/></svg></i>'

const protocolItems = [
  { label: 'HTTP (device pull)', value: 'http' },
  { label: 'TFTP (device pull)', value: 'tftp' },
  { label: 'SCP (push from storage)', value: 'scp' },
  { label: 'SFTP (push from storage)', value: 'sftp' },
]

const deviceItems = computed(() => devices.value.map((d) => ({ label: d.name, value: d.name })))
const selectedIsFile = computed(() => selected.value && !selected.value.is_dir)
const selectedIsNode = computed(() => !!selected.value)

const menuItems = computed(() => {
  if (!menu.value.open) return []
  const node = menu.value.node
  const write = canWrite.value
  if (!node) {
    return write
      ? [
          { id: 'mkdir', label: 'New folder' },
          { id: 'upload', label: 'Upload file' },
        ]
      : []
  }
  if (node.is_dir) {
    if (!write) return []
    return [
      { id: 'mkdir', label: 'New folder' },
      { id: 'rename', label: 'Rename folder' },
      { id: 'delete', label: 'Delete folder', danger: true },
      { id: 'upload', label: 'Upload file' },
    ]
  }
  const items = [{ id: 'view', label: write ? 'View/edit file' : 'View file' }]
  if (write) {
    items.push(
      { id: 'rename', label: 'Rename file' },
      { id: 'delete', label: 'Delete file', danger: true },
    )
  }
  items.push({ id: 'download', label: 'Download file' })
  return items
})

function errMsg(err, fallback) {
  const data = err.response?.data
  if (data instanceof ArrayBuffer) {
    try {
      const parsed = JSON.parse(new TextDecoder().decode(data))
      if (parsed?.error) return parsed.error
    } catch {
      /* not JSON */
    }
  }
  return data?.error ?? err.message ?? fallback
}

function joinPath(dir, name) {
  if (!dir || dir === '/') return '/' + name
  return dir.replace(/\/+$/, '') + '/' + name
}

function parentPath(p) {
  const parts = (p || '').split('/').filter(Boolean)
  parts.pop()
  return parts.length ? '/' + parts.join('/') : '/'
}

function targetDir() {
  const n = selected.value
  if (!n) return '/'
  if (n.is_dir) return n.path
  return parentPath(n.path)
}

function formatSize(row) {
  if (row?.is_dir) return ''
  const n = row?.size ?? 0
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`
  if (n < 1024 * 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MiB`
  return `${(n / (1024 * 1024 * 1024)).toFixed(2)} GiB`
}

function formatTime(iso) {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d
    .toISOString()
    .replace('T', ' ')
    .replace(/\.\d+Z$/, ' UTC')
}

function payload(node) {
  if (!node) return null
  const data = node.data ?? {}
  return {
    name: data.name || node.title,
    path: data.path || node.key,
    is_dir: data.is_dir ?? node.type === 'folder',
    size: data.size ?? 0,
    mod_time: data.mod_time,
  }
}

function toWbNode(entry) {
  const isDir = !!entry.is_dir
  const lazy = isDir && entry.has_children !== false
  const node = {
    key: entry.path,
    title: entry.name,
    lazy,
    type: isDir ? 'folder' : 'file',
    name: entry.name,
    path: entry.path,
    is_dir: isDir,
    size: entry.size ?? 0,
    mod_time: entry.mod_time,
  }
  if (!lazy) node.children = []
  return node
}

function sortEntries(rows) {
  return (rows ?? []).slice().sort((a, b) => {
    if (!!a.is_dir !== !!b.is_dir) return a.is_dir ? -1 : 1
    return compareText(a.name, b.name)
  })
}

function renderCell(e) {
  const data = e.node.data ?? {}
  for (const col of Object.values(e.renderColInfosById ?? {})) {
    if (col.id === 'kind') {
      col.elem.textContent = e.node.type === 'folder' ? 'Folder' : 'File'
    } else if (col.id === 'size') {
      col.elem.textContent = formatSize(data)
    } else if (col.id === 'mod_time') {
      col.elem.textContent = formatTime(data.mod_time)
    }
  }
}

function eventElement(ev) {
  const target = ev.target
  return target?.nodeType === 3 ? target.parentElement : target
}

function expanderFromEvent(ev) {
  const expander = eventElement(ev)?.closest?.('i.wb-expander')
  if (!expander || expander.classList.contains('wb-indent')) return null
  return expander
}

function destroyTree() {
  if (el.value && onContextMenu) {
    el.value.removeEventListener('contextmenu', onContextMenu)
    onContextMenu = null
  }
  if (el.value && onExpanderDown) {
    el.value.removeEventListener('mousedown', onExpanderDown, true)
    onExpanderDown = null
  }
  if (onExpanderUp) {
    document.removeEventListener('mouseup', onExpanderUp, true)
    onExpanderUp = null
  }
  expanderPress = null
  if (tree) {
    tree.resizeObserver?.disconnect()
    tree = null
  }
}

function closeMenu() {
  menu.value = { ...menu.value, open: false }
}

function bindContextMenu() {
  if (!el.value || onContextMenu) return
  onContextMenu = (ev) => {
    ev.preventDefault()
    const wb = Wunderbaum.getNode(ev)
    const node = wb ? payload(wb) : null
    if (wb) wb.setActive()
    selected.value = node
    const x = Math.max(8, Math.min(ev.clientX, window.innerWidth - 220))
    const y = Math.max(8, Math.min(ev.clientY, window.innerHeight - 220))
    menu.value = { open: true, x, y, node }
  }
  el.value.addEventListener('contextmenu', onContextMenu)
}

// The name cell is draggable. Chrome then drops a click when the pointer
// moves a couple of pixels between press and release, which is what happens
// on the 14px +/− control. Toggle on mouseup instead, and cancel the press
// so that gesture does not start a drag.
function bindExpander() {
  if (!el.value || onExpanderDown) return
  onExpanderDown = (ev) => {
    if (ev.button !== 0 || !expanderFromEvent(ev)) return
    const node = Wunderbaum.getNode(ev)
    if (!node || node.type !== 'folder') return
    ev.preventDefault()
    ev.stopPropagation()
    expanderPress = { node, x: ev.clientX, y: ev.clientY }
  }
  onExpanderUp = (ev) => {
    const press = expanderPress
    expanderPress = null
    if (!press || ev.button !== 0) return
    const dx = ev.clientX - press.x
    const dy = ev.clientY - press.y
    if (dx * dx + dy * dy > 12 * 12) return
    press.node.setExpanded(!press.node.isExpanded())
  }
  el.value.addEventListener('mousedown', onExpanderDown, true)
  document.addEventListener('mouseup', onExpanderUp, true)
}

function isDescendantPath(parent, child) {
  if (!parent || !child) return false
  if (parent === '/') return child !== '/'
  return child === parent || child.startsWith(parent + '/')
}

function buildTree(source) {
  if (!el.value) return
  tree = new Wunderbaum({
    element: el.value,
    id: 'software',
    header: true,
    debugLevel: 0,
    rowHeightPx: 28,
    navigationModeOption: 'row',
    iconMap: {
      ...Wunderbaum.iconMaps?.bootstrap,
      expanderExpanded: '<i class="wb-expander">−</i>',
      expanderCollapsed: '<i class="wb-expander">+</i>',
      expanderLazy: '<i class="wb-expander">+</i>',
      folder: folderIcon,
      folderOpen: folderOpenIcon,
      folderLazy: folderIcon,
    },
    source,
    columns: [
      { id: '*', title: 'Name', width: '*' },
      { id: 'kind', title: 'Type', width: '90px' },
      { id: 'size', title: 'Size', width: '100px' },
      { id: 'mod_time', title: 'Modified', width: '180px' },
    ],
    types: {
      folder: { icon: true },
      file: { icon: false },
    },
    lazyLoad: (e) => listSoftware(e.node.key).then((rows) => sortEntries(rows).map(toWbNode)),
    render: renderCell,
    click: (e) => {
      // mouseup already toggled. Returning false keeps the grid click from
      // toggling the folder a second time.
      if (e.event && expanderFromEvent(e.event)) return false
    },
    activate: (e) => {
      selected.value = payload(e.node)
    },
    dblclick: (e) => {
      const node = payload(e.node)
      if (!node || node.is_dir) return
      openEdit(node)
    },
    deactivate: () => {
      selected.value = null
    },
    dnd: canWrite.value
      ? {
          dragStart: () => true,
          dragEnter: (e) => (e.node.type === 'folder' ? ['over'] : false),
          drop: (e) => {
            const source = e.sourceNode
            const target = e.node
            if (!source || !target || target.type !== 'folder') return
            const from = source.data?.path || source.key
            const destDir = target.data?.path || target.key
            if (from === destDir || isDescendantPath(from, destDir)) return
            const to = joinPath(destDir, source.data?.name || source.title)
            moveSoftware(from, to)
              .then(() => refreshDir(parentPath(from), destDir))
              .catch((err) => toast.add({ title: errMsg(err, 'Could not move'), color: 'error' }))
          },
        }
      : undefined,
  })
  bindContextMenu()
  bindExpander()
}

function load() {
  loading.value = true
  error.value = null
  return listSoftware('/')
    .then((rows) => {
      const source = sortEntries(rows).map(toWbNode)
      if (tree) {
        return tree.load(source)
      }
      buildTree(source)
    })
    .catch((err) => {
      error.value = errMsg(err, 'Failed to list the repository.')
      if (!tree) buildTree([])
    })
    .finally(() => {
      loading.value = false
    })
}

async function refreshDir(...dirs) {
  const keep = selected.value?.path
  const unique = [...new Set(dirs.filter(Boolean))]
  const needRoot = unique.some((d) => d === '/')
  if (needRoot || !tree) {
    await load()
  }
  for (const dir of unique) {
    if (dir === '/') continue
    const node = tree?.findKey(dir)
    if (!node) continue
    node.resetLazy()
    await node.setExpanded(true)
  }
  if (keep) {
    const node = tree?.findKey(keep)
    if (node) node.setActive()
  }
}

function openMkdir() {
  mkdirName.value = ''
  mkdirOpen.value = true
}

function saveMkdir() {
  const name = mkdirName.value.trim()
  if (!name) return
  const dir = targetDir()
  mkdirSaving.value = true
  mkdirSoftware(joinPath(dir, name))
    .then(() => {
      mkdirOpen.value = false
      return refreshDir(dir)
    })
    .catch((err) => toast.add({ title: errMsg(err, 'Could not create folder'), color: 'error' }))
    .finally(() => {
      mkdirSaving.value = false
    })
}

function openRename() {
  const n = selected.value
  if (!n) return
  renameFrom.value = n.path
  renameTo.value = n.name
  renameIsDir.value = !!n.is_dir
  renameOpen.value = true
}

function saveRename() {
  const name = renameTo.value.trim()
  if (!name) return
  const from = renameFrom.value
  const parent = parentPath(from)
  renameSaving.value = true
  moveSoftware(from, joinPath(parent, name))
    .then(() => {
      renameOpen.value = false
      selected.value = null
      return refreshDir(parent)
    })
    .catch((err) => toast.add({ title: errMsg(err, 'Could not rename'), color: 'error' }))
    .finally(() => {
      renameSaving.value = false
    })
}

async function removeNode(node) {
  if (!node?.path) return
  const kind = node.is_dir ? 'folder' : 'file'
  const detail = node.is_dir ? 'The folder must be empty.' : ''
  if (!(await confirmDelete(`${kind} ${node.name || node.path}`, detail))) return
  const parent = parentPath(node.path)
  deleting.value = true
  deleteSoftware(node.path)
    .then(() => {
      renameOpen.value = false
      if (selected.value?.path === node.path) selected.value = null
      return refreshDir(parent)
    })
    .catch((err) => toast.add({ title: errMsg(err, 'Could not delete'), color: 'error' }))
    .finally(() => {
      deleting.value = false
    })
}

function removeSelected() {
  return removeNode(selected.value)
}

function downloadNode(node) {
  if (!node || node.is_dir) return
  downloading.value = true
  downloadSoftware(node.path, node.name)
    .catch((err) => toast.add({ title: errMsg(err, 'Download failed'), color: 'error' }))
    .finally(() => {
      downloading.value = false
    })
}

function runMenu(id) {
  const node = menu.value.node
  closeMenu()
  if (node) selected.value = node
  if (id === 'mkdir') openMkdir()
  else if (id === 'rename') openRename()
  else if (id === 'delete') removeNode(node)
  else if (id === 'upload') pickFiles()
  else if (id === 'download') downloadNode(node)
  else if (id === 'view') openEdit(node)
}

function openEdit(node) {
  if (!node || node.is_dir) return
  editPath.value = node.path
  editName.value = node.name
  editText.value = ''
  editOriginal.value = ''
  editError.value = ''
  editMarkdown.value = isMarkdownName(node.name)
  editLoading.value = true
  editOpen.value = true
  readSoftwareText(node.path)
    .then((text) => {
      if (editPath.value !== node.path) return
      editText.value = text
      editOriginal.value = text
    })
    .catch((err) => {
      if (editPath.value !== node.path) return
      editError.value = errMsg(err, 'Could not open file')
    })
    .finally(() => {
      if (editPath.value === node.path) editLoading.value = false
    })
}

// The markdown editor may rewrite the loaded text while it mounts. Treat that
// as the saved baseline so opening a file is not an unsaved change.
watch(editLoading, (loading) => {
  if (loading || !editOpen.value) return
  nextTick(() =>
    nextTick(() => {
      editOriginal.value = editText.value
      editForm.value?.markClean()
    }),
  )
})

function saveEdit() {
  if (!canWrite.value || editLoading.value || editError.value) return
  if (editText.value === editOriginal.value) {
    editOpen.value = false
    return
  }
  editSaving.value = true
  const name = editName.value || 'file'
  const type = editMarkdown.value ? 'text/markdown' : 'text/plain'
  const file = new File([editText.value], name, { type })
  uploadSoftware(editPath.value, file)
    .then(() => {
      editOpen.value = false
      toast.add({ title: 'Saved', color: 'success' })
      return refreshDir(parentPath(editPath.value))
    })
    .catch((err) => toast.add({ title: errMsg(err, 'Could not save file'), color: 'error' }))
    .finally(() => {
      editSaving.value = false
    })
}

function pickFiles() {
  fileInput.value?.click()
}

function onFiles(ev) {
  const files = [...(ev.target.files ?? [])]
  ev.target.value = ''
  if (!files.length) return
  const dir = targetDir()
  uploading.value = true
  Promise.all(files.map((f) => uploadSoftware(joinPath(dir, f.name), f)))
    .then(() => refreshDir(dir))
    .catch((err) => toast.add({ title: errMsg(err, 'Upload failed'), color: 'error' }))
    .finally(() => {
      uploading.value = false
    })
}

function openCopy() {
  const n = selected.value
  if (!n || n.is_dir) return
  copyFrom.value = n.path
  copyDest.value = n.name
  copyProtocol.value = 'http'
  copyDevice.value = undefined
  copyOpen.value = true
  if (!devices.value.length) {
    getDevices()
      .then((data) => {
        devices.value = data ?? []
      })
      .catch((err) => toast.add({ title: errMsg(err, 'Failed to load devices'), color: 'error' }))
  }
}

function saveCopy() {
  if (!copyDevice.value) return
  copySaving.value = true
  copySoftware({
    path: copyFrom.value,
    device: copyDevice.value,
    protocol: copyProtocol.value,
    destination: copyDest.value,
  })
    .then(() => {
      copyOpen.value = false
      toast.add({
        title: 'Copy started',
        description: 'Progress is in the log panel. The storage worker runs the transfer.',
        color: 'success',
      })
    })
    .catch((err) => toast.add({ title: errMsg(err, 'Could not start copy'), color: 'error' }))
    .finally(() => {
      copySaving.value = false
    })
}

function onDocClick() {
  if (menu.value.open) closeMenu()
}

onMounted(() => {
  document.addEventListener('click', onDocClick)
  nextTick(() => load())
})
onBeforeUnmount(() => {
  document.removeEventListener('click', onDocClick)
  destroyTree()
})
</script>

<template>
  <div class="card">
    <div class="flex flex-wrap items-center justify-between gap-3 mb-4">
      <div>
        <div class="flex items-center gap-1">
          <div class="font-semibold text-lg">Software</div>
          <InfoPopover label="About the software repository">
            <ul>
              <li>Router and switch images.</li>
              <li>HTTP and TFTP are pulled by the device.</li>
              <li>SCP and SFTP are pushed from the storage host.</li>
              <li>Click + or − to expand or collapse a folder.</li>
              <li>Right-click a row for folder and file actions.</li>
              <li>Double-click a file to view it.</li>
              <li v-if="canWrite">Drag a row onto a folder to move it.</li>
            </ul>
          </InfoPopover>
        </div>
      </div>
      <div class="flex flex-wrap gap-2">
        <UButton
          :label="canWrite ? 'View/edit' : 'View'"
          icon="i-lucide-file-pen"
          color="neutral"
          variant="outline"
          :disabled="!selectedIsFile"
          @click="openEdit(selected)"
        />
        <UButton
          v-if="canWrite"
          label="New folder"
          icon="i-lucide-folder-plus"
          color="neutral"
          variant="outline"
          @click="openMkdir"
        />
        <UButton
          v-if="canWrite"
          label="Upload"
          icon="i-lucide-upload"
          :loading="uploading"
          @click="pickFiles"
        />
        <UButton
          v-if="canWrite"
          label="Copy to device"
          icon="i-lucide-hard-drive-download"
          color="neutral"
          variant="outline"
          :disabled="!selectedIsFile"
          @click="openCopy"
        />
        <UButton
          v-if="canWrite"
          label="Rename"
          icon="i-lucide-pencil"
          color="neutral"
          variant="outline"
          :disabled="!selectedIsNode"
          @click="openRename"
        />
        <UButton
          v-if="canWrite"
          label="Delete"
          icon="i-lucide-trash"
          color="error"
          variant="outline"
          :disabled="!selectedIsNode"
          :loading="deleting"
          @click="removeSelected"
        />
        <input ref="fileInput" type="file" class="hidden" multiple @change="onFiles" />
      </div>
    </div>

    <p v-if="canWrite" class="mb-3 text-sm text-muted-color">
      New folder and upload:
      <span class="font-mono">{{ targetDir() }}</span>
    </p>

    <div v-if="error" class="mb-4">
      <UAlert color="error" variant="subtle" :title="error" />
    </div>

    <div v-if="loading" class="flex justify-center p-3">
      <UIcon name="i-lucide-loader-2" class="size-6 animate-spin" />
    </div>

    <div ref="el" class="ipam-tree min-h-96 h-[min(70vh,40rem)]" />
  </div>

  <FormModal v-model:open="mkdirOpen" :source="mkdirName" title="New folder">
    <template #body>
      <form id="software-mkdir" class="space-y-3" @submit.prevent="saveMkdir">
        <p class="text-sm text-muted-color">{{ targetDir() }}</p>
        <UFormField label="Name">
          <UInput v-model="mkdirName" class="w-full" required />
        </UFormField>
      </form>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton class="ms-auto" color="neutral" variant="ghost" type="button" @click="close"
          >Cancel</UButton
        >
        <UButton type="submit" form="software-mkdir" :loading="mkdirSaving">Create</UButton>
      </div>
    </template>
  </FormModal>

  <FormModal v-model:open="renameOpen" :source="renameTo" title="Rename">
    <template #body>
      <form id="software-rename" class="space-y-3" @submit.prevent="saveRename">
        <UFormField label="New name">
          <UInput v-model="renameTo" class="w-full" required />
        </UFormField>
      </form>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton
          v-if="canWrite"
          label="Delete"
          icon="i-lucide-trash"
          color="error"
          variant="ghost"
          :loading="deleting"
          @click="
            removeNode({
              path: renameFrom,
              name: renameTo.trim() || renameFrom,
              is_dir: renameIsDir,
            })
          "
        />
        <UButton class="ms-auto" color="neutral" variant="ghost" type="button" @click="close"
          >Cancel</UButton
        >
        <UButton type="submit" form="software-rename" :loading="renameSaving">Rename</UButton>
      </div>
    </template>
  </FormModal>

  <FormModal
    ref="editForm"
    v-model:open="editOpen"
    :source="editText"
    :loading="editLoading"
    :title="editName || 'File'"
    :ui="{ content: 'w-[min(96vw,76rem)] sm:max-w-[min(96vw,76rem)]!' }"
  >
    <template #body>
      <form id="software-edit" class="space-y-3" @submit.prevent="saveEdit">
        <p class="font-mono text-sm text-muted-color break-all">{{ editPath }}</p>
        <div v-if="editLoading" class="flex justify-center py-16">
          <UIcon name="i-lucide-loader-2" class="size-6 animate-spin" />
        </div>
        <UAlert v-else-if="editError" color="error" variant="subtle" :title="editError" />
        <UEditor
          v-else-if="editMarkdown"
          v-slot="{ editor }"
          v-model="editText"
          content-type="markdown"
          :editable="canWrite"
          :image="false"
          :mention="false"
          class="software-md w-full"
          :ui="{
            content: 'max-h-[65vh] overflow-y-auto',
            base: 'min-h-[50vh] px-4 py-3 outline-none',
          }"
        >
          <UEditorToolbar
            v-if="canWrite"
            :editor="editor"
            :items="markdownToolbar"
            class="border-b border-default px-2 py-1"
          />
        </UEditor>
        <textarea
          v-else
          v-model="editText"
          class="w-full min-h-[60vh] resize-y rounded-md border border-default bg-default p-3 font-mono text-sm"
          spellcheck="false"
          :readonly="!canWrite"
        />
      </form>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton class="ms-auto" color="neutral" variant="ghost" type="button" @click="close">{{
          canWrite ? 'Cancel' : 'Close'
        }}</UButton>
        <UButton
          v-if="canWrite"
          type="submit"
          form="software-edit"
          :loading="editSaving"
          :disabled="editLoading || !!editError"
          >Save</UButton
        >
      </div>
    </template>
  </FormModal>

  <FormModal v-model:open="copyOpen" :source="copyDest" title="Copy to device">
    <template #body>
      <form id="software-copy" class="space-y-3" @submit.prevent="saveCopy">
        <p class="text-sm text-muted-color">{{ copyFrom }}</p>
        <UFormField label="Device">
          <USelect v-model="copyDevice" :items="deviceItems" class="w-full" />
        </UFormField>
        <UFormField label="Protocol">
          <USelect v-model="copyProtocol" :items="protocolItems" class="w-full" />
        </UFormField>
        <UFormField label="On-device destination">
          <UInput v-model="copyDest" class="w-full" placeholder="flash:image.bin" />
        </UFormField>
      </form>
    </template>
    <template #footer="{ close }">
      <div class="flex w-full gap-2">
        <UButton class="ms-auto" color="neutral" variant="ghost" type="button" @click="close"
          >Cancel</UButton
        >
        <UButton type="submit" form="software-copy" :loading="copySaving">Copy</UButton>
      </div>
    </template>
  </FormModal>

  <div
    v-if="menu.open && menuItems.length"
    class="ipam-context-menu"
    :style="{ left: menu.x + 'px', top: menu.y + 'px' }"
    @click.stop
  >
    <button
      v-for="item in menuItems"
      :key="item.id"
      :class="{ danger: item.danger }"
      type="button"
      :disabled="item.id === 'download' && downloading"
      @click="runMenu(item.id)"
    >
      {{ item.label }}
    </button>
  </div>
</template>

<style scoped>
.software-md :deep(.tiptap) {
  min-height: 50vh;
}
.software-md :deep(.tiptap h1) {
  font-size: 1.5rem;
  font-weight: 650;
  margin: 0.75rem 0 0.4rem;
}
.software-md :deep(.tiptap h2) {
  font-size: 1.25rem;
  font-weight: 650;
  margin: 0.7rem 0 0.35rem;
}
.software-md :deep(.tiptap h3) {
  font-size: 1.1rem;
  font-weight: 650;
  margin: 0.6rem 0 0.3rem;
}
.software-md :deep(.tiptap p) {
  margin: 0.35rem 0;
}
.software-md :deep(.tiptap ul),
.software-md :deep(.tiptap ol) {
  margin: 0.35rem 0;
  padding-left: 1.4rem;
}
.software-md :deep(.tiptap ul) {
  list-style: disc;
}
.software-md :deep(.tiptap ol) {
  list-style: decimal;
}
.software-md :deep(.tiptap blockquote) {
  margin: 0.5rem 0;
  padding-left: 0.75rem;
  border-left: 3px solid var(--ui-border);
}
.software-md :deep(.tiptap pre) {
  margin: 0.5rem 0;
  padding: 0.6rem 0.75rem;
  border-radius: 0.375rem;
  background: var(--ui-bg-muted);
  overflow-x: auto;
}
.software-md :deep(.tiptap code) {
  font-family: ui-monospace, monospace;
  font-size: 0.9em;
}
.software-md :deep(.tiptap a) {
  color: var(--ui-primary);
  text-decoration: underline;
}

:deep(.ipam-tree span.wb-node i.wb-icon) {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  box-sizing: border-box;
  width: 14px;
  height: 14px;
  margin: 0 6px 0 0;
  padding: 0;
  flex-shrink: 0;
  color: var(--ui-text-muted, var(--ui-text-dimmed, var(--ui-text)));
}

:deep(.ipam-tree span.wb-node i.wb-icon svg) {
  display: block;
  width: 100%;
  height: 100%;
}

:deep(.ipam-tree span.wb-node i.wb-expander:not(.wb-indent)) {
  position: relative;
}

:deep(.ipam-tree span.wb-node i.wb-expander:not(.wb-indent)::after) {
  content: '';
  position: absolute;
  inset: -5px;
}
</style>
