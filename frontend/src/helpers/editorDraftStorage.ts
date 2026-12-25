import {isEditorContentEmpty} from '@/helpers/editorContentEmpty'

const STORAGE_KEY_PREFIX = 'editorDraft'
const BASE_KEY_PREFIX = 'editorDraftBase'

/**
 * Save editor content to local storage
 */
export function saveEditorDraft(storageKey: string, content: string) {
	if (!storageKey) {
		return
	}

	const key = `${STORAGE_KEY_PREFIX}-${storageKey}`

	try {
		if (!content || isEditorContentEmpty(content)) {
			// Remove empty drafts
			localStorage.removeItem(key)
			return
		}

		localStorage.setItem(key, content)
	} catch (error) {
		console.warn('Failed to save editor draft:', error)
	}
}

/**
 * Load editor content from local storage
 */
export function loadEditorDraft(storageKey: string): string | null {
	if (!storageKey) {
		return null
	}

	const key = `${STORAGE_KEY_PREFIX}-${storageKey}`
	
	try {
		return localStorage.getItem(key)
	} catch (error) {
		console.warn('Failed to load editor draft:', error)
		return null
	}
}

/**
 * Clear editor content from local storage. With `saved`, only when the draft is
 * still that text: what was typed since is not saved yet.
 */
export function clearEditorDraft(storageKey: string, saved?: string) {
	if (!storageKey) {
		return
	}

	const key = `${STORAGE_KEY_PREFIX}-${storageKey}`
	
	try {
		if (saved !== undefined && localStorage.getItem(key) !== saved) {
			return
		}
		localStorage.removeItem(key)
		localStorage.removeItem(`${BASE_KEY_PREFIX}-${storageKey}`)
	} catch (error) {
		console.warn('Failed to clear editor draft:', error)
	}
}

/**
 * Delete the drafts of task descriptions from before they said whose they are. Nobody can tell who may read them.
 */
export function deleteDraftsOfUnknownPeople() {
	try {
		Object.keys(localStorage)
			.filter(key => /^editorDraft(Base)?-task-description-\d+$/.test(key))
			.forEach(key => localStorage.removeItem(key))
	} catch (error) {
		console.warn('Failed to delete old editor drafts:', error)
	}
}

/**
 * Remember which stored text the draft was typed on, to notice later that the stored one is newer
 */
export function saveEditorDraftBase(storageKey: string, base: string) {
	try {
		localStorage.setItem(`${BASE_KEY_PREFIX}-${storageKey}`, base)
	} catch (error) {
		console.warn('Failed to save the base of an editor draft:', error)
	}
}

export function loadEditorDraftBase(storageKey: string): string | null {
	try {
		return localStorage.getItem(`${BASE_KEY_PREFIX}-${storageKey}`)
	} catch (error) {
		console.warn('Failed to load the base of an editor draft:', error)
		return null
	}
}
