import {computed, effectScope, reactive, toValue, watch, type MaybeRefOrGetter} from 'vue'

import {useAuthStore} from '@/stores/auth'

const STORAGE_KEY_PREFIX = 'unsentTasks'

interface Box {
	typed: string
	// Handed to the server and not answered yet.
	sending: string[]
}

// Shared by all pages: a task that fails after its list was left goes back into the box of that list.
const boxes = new Map<string, Box>()

const below = (...texts: string[]) => texts.filter(text => text !== '').join('\n')

function load(key: string): string {
	try {
		return localStorage.getItem(key) ?? ''
	} catch (error) {
		console.warn('Failed to load unsent tasks:', error)
		return ''
	}
}

function store(key: string, text: string) {
	try {
		if (text === '') localStorage.removeItem(key)
		else localStorage.setItem(key, text)
	} catch (error) {
		console.warn('Failed to save unsent tasks:', error)
	}
}

function openBox(key: string): Box {
	const known = boxes.get(key)
	if (known) return known

	const box = reactive<Box>({typed: load(key), sending: []})
	boxes.set(key, box)
	// Not tied to the page that opened it first.
	effectScope(true).run(() => watch(
		() => below(...box.sending, box.typed),
		text => store(key, text),
		{flush: 'sync'},
	))
	return box
}

/**
 * What was typed into the box for new tasks and is not on the server yet, one box for each person and list.
 * It survives going to another page, a failed save and a reload.
 */
export function useUnsentTasks(list: MaybeRefOrGetter<number | undefined>) {
	const authStore = useAuthStore()
	const box = computed(() => openBox(`${STORAGE_KEY_PREFIX}-${authStore.identityKey}-${toValue(list) ?? 'home'}`))

	return {
		typed: computed({
			get: () => box.value.typed,
			set: text => { box.value.typed = text },
		}),

		/** Empties the box at once and puts back what `send` leaves over, also when the page is gone by then. */
		async handOver(send: (text: string) => Promise<string>) {
			const from = box.value
			const text = from.typed
			from.sending.push(text)
			from.typed = ''
			let left = text
			try {
				left = await send(text)
			} finally {
				// First back into the box, so that there is no moment without a copy.
				from.typed = below(left, from.typed)
				from.sending.splice(from.sending.indexOf(text), 1)
			}
		},
	}
}
