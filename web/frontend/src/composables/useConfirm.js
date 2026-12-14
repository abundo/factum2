// useConfirm: a Yes/No question (ConfirmDialog, mounted once in App.vue,
// so it stacks over a form's modal). confirmDelete(what, detail) asks
// "Delete <what>?" and resolves to true on Yes, false on No or when the
// dialog is closed.
//
// ask({ actions: [...] }) resolves to the chosen action key (or false when
// dismissed). Used for Save / Discard / Cancel leave prompts.
import { reactive } from 'vue'

const state = reactive({
  open: false,
  title: '',
  message: '',
  detail: '',
  actions: null,
  resolve: null,
})

export function useConfirm() {
  function ask({ title, message, detail = '', actions = null }) {
    state.resolve?.(false)
    return new Promise((resolve) =>
      Object.assign(state, { open: true, title, message, detail, actions, resolve }),
    )
  }

  function confirmDelete(what, detail = '') {
    return ask({ title: 'Delete', message: `Delete ${what}?`, detail })
  }

  function done(result) {
    const resolve = state.resolve
    Object.assign(state, { open: false, resolve: null, actions: null })
    resolve?.(result)
  }

  return { state, ask, confirmDelete, done }
}
