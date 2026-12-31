/**
 * The anchored editor's key table (spec "Editing" › "Anchored editor"), as a pure function of
 * the key and the editor's state. The combobox and the editor host act on the result.
 */

/** Where focus is: the combobox, a scope radio, or a button such as Stage or Cancel. */
export type EditorFocus = 'combobox' | 'scope' | 'stage'

export type EditorKeyAction =
  | 'open'
  | 'move-next'
  | 'move-prev'
  | 'accept'
  | 'accept-and-stage'
  | 'stage'
  | 'close-list'
  | 'cancel'
  | 'none'

export interface KeyLike {
  key: string
  ctrlKey?: boolean
  metaKey?: boolean
  altKey?: boolean
  shiftKey?: boolean
  isComposing?: boolean
  /** Safari reports 229 on the Enter that ends a composition, after `isComposing` clears. */
  keyCode?: number
  repeat?: boolean
}

export interface EditorKeyState {
  listOpen: boolean
  /**
   * Whether the open list has a highlighted choice. Without one, Enter stages the typed text as if
   * the list were closed. Defaults to true.
   */
  highlighted?: boolean
  valid: boolean
  focus: EditorFocus
  /** Whether a plain Enter on the open list stages the accepted choice too. */
  acceptStages?: boolean
}

/**
 * Maps a key press to the editor action the key table assigns it.
 *
 * Tab always returns `none`: focus moves in normal order and never changes scope. Keys the
 * focused control handles natively (typing into an open list, arrows in the scope group, Enter
 * on a button) also return `none`, as do keys during an input method composition, arrows with
 * Ctrl, Cmd, or Alt, Enter with Shift or Alt, and a held Enter's repeats. A plain Enter on the
 * open list accepts the highlighted choice, and stages it too only with `acceptStages`;
 * otherwise staging takes a second press, which a held Enter's repeats never make. With nothing
 * highlighted, Enter stages the typed text.
 */
export function editorKey(event: KeyLike, state: EditorKeyState): EditorKeyAction {
  // kit-ui-check-ignore: this key table takes plain objects, not only KeyboardEvents.
  if (event.isComposing || event.keyCode === 229) return 'none'
  const inCombobox = state.focus === 'combobox'
  const listOpen = inCombobox && state.listOpen
  switch (event.key) {
    case 'Escape':
      return listOpen ? 'close-list' : 'cancel'
    case 'Enter':
      return enterAction(event, state, listOpen)
    case 'ArrowDown':
      return inCombobox && plainArrow(event) ? (listOpen ? 'move-next' : 'open') : 'none'
    case 'ArrowUp':
      return inCombobox && plainArrow(event) ? (listOpen ? 'move-prev' : 'open') : 'none'
    default:
      return inCombobox && !listOpen && isTyping(event) ? 'open' : 'none'
  }
}

function enterAction(event: KeyLike, state: EditorKeyState, listOpen: boolean): EditorKeyAction {
  if (event.repeat || event.shiftKey || event.altKey) return 'none'
  const staging = event.ctrlKey === true || event.metaKey === true
  if (listOpen && state.highlighted !== false) {
    return staging || state.acceptStages ? 'accept-and-stage' : 'accept'
  }
  if (!state.valid) return 'none'
  if (staging || state.focus === 'combobox' || state.focus === 'scope') return 'stage'
  return 'none'
}

function plainArrow(event: KeyLike): boolean {
  return !event.ctrlKey && !event.metaKey && !event.altKey
}

function isTyping(event: KeyLike): boolean {
  if (event.key === 'Backspace' || event.key === 'Delete') return true
  if (event.ctrlKey || event.metaKey) return false
  return Array.from(event.key).length === 1
}

/**
 * The key table for a control outside the combobox: a scope radio, a button, or the group step.
 * A control with an open popup, such as the group list, keeps its own keys.
 */
export function controlKey(
  event: KeyLike,
  control: Element,
  valid: boolean,
): 'stage' | 'cancel' | 'none' {
  if (control.getAttribute('aria-expanded') === 'true') return 'none'
  const focus = control.getAttribute('role') === 'radio' ? 'scope' : 'stage'
  const action = editorKey(event, { listOpen: false, valid, focus })
  return action === 'stage' || action === 'cancel' ? action : 'none'
}
