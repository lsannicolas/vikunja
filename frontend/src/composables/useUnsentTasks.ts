import {computed, effectScope, reactive, toValue, watch, type EffectScope, type MaybeRefOrGetter} from 'vue'

import {newCreateId} from '@/client/createIds'
import type {Task} from '@/client/generated'
import {MILLISECONDS_A_MINUTE} from '@/constants/date'
import {useAuthStore} from '@/stores/auth'

const STORAGE_KEY_PREFIX = 'unsentTasks'
const TRIES_KEY_PREFIX = 'unsentTasksTries'

// A little longer than the server remembers what it made (pkg/routes/remember_creates.go). After that the id is worth
// nothing, and "tomorrow" should mean the day it is sent.
const TRY_KEPT = 20 * MILLISECONDS_A_MINUTE

/** Lines that were handed to the server. Sent again without a change they are the very same request. */
export interface SendTry {
	id: string
	text: string
	at: number
	// What was made of the lines. Made anew, "in 2 hours" would be another task.
	tasks?: Task[]
	// A correction to a single unanswered line. Replay the original before editing it.
	edited?: boolean
}

interface Box {
	typed: string
	// Handed to the server and not answered yet.
	sending: string[]
	tries: SendTry[]
}

// Shared by all pages: a task that fails after its list was left goes back into the box of that list.
const boxes = new Map<string, {box: Box, scope: EffectScope}>()
// The tries that are on their way. The same lines typed once more meanwhile are wanted twice.
const onTheirWay = new Set<string>()

const below = (...texts: string[]) => texts.filter(text => text !== '').join('\n')

function load(key: string): string {
	try {
		return localStorage.getItem(key) ?? ''
	} catch (error) {
		console.warn('Failed to load unsent tasks:', error)
		return ''
	}
}

function loadTries(key: string): SendTry[] {
	try {
		return JSON.parse(load(key) || '[]')
	} catch {
		return []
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

/** Empties the memory. A request that ends later finds no box to write to; the browser keeps what it has. */
export function forgetUnsentTasks() {
	boxes.forEach(({scope}) => scope.stop())
	boxes.clear()
	onTheirWay.clear()
}

function openBox(owner: string, authStore: ReturnType<typeof useAuthStore>): Box {
	const known = boxes.get(owner)
	if (known) return known.box

	const key = `${STORAGE_KEY_PREFIX}-${owner}`
	const triesKey = `${TRIES_KEY_PREFIX}-${owner}`
	const box = reactive<Box>({typed: load(key), sending: [], tries: loadTries(triesKey)})
	// Not tied to the page that opened it first.
	const scope = effectScope(true)
	boxes.set(owner, {box, scope})
	scope.run(() => {
		watch(() => below(...box.sending, box.typed), text => store(key, text), {flush: 'sync'})
		watch(
			() => box.tries.length === 0 ? '' : JSON.stringify(box.tries),
			tries => store(triesKey, tries),
			{flush: 'sync'},
		)
		// Signed out, or someone else is there.
		watch(() => authStore.identityKey, forgetUnsentTasks, {flush: 'sync'})
	})
	return box
}

// A try is found again above what was typed since, unless that starts with a subtask of its last line.
const startsWithTry = (text: string, {text: tried}: SendTry) => text === tried
	|| (text.startsWith(`${tried}\n`) && !/^\s*\n[ \t]+\S/.test(text.slice(tried.length)))

// The tries that `text` is made of, from top to bottom: those made before, and a new one for the rest.
function triesFor(box: Box, text: string): SendTry[] {
	box.tries = box.tries.filter(({at}) => Date.now() - at < TRY_KEPT)
	const parts: SendTry[] = []
	let rest = text
	while (rest.trim() !== '') {
		const [again] = box.tries
			.filter(item => !parts.includes(item) && !onTheirWay.has(item.id) && startsWithTry(rest, item))
			.sort((a, b) => b.text.length - a.text.length)
		if (!again) break
		parts.push(again)
		rest = rest.slice(again.text.length + 1)
	}
	if (rest.trim() !== '' || parts.length === 0) {
		box.tries.push({id: newCreateId(), text: rest, at: Date.now()})
		// From the box, so that a change to it is stored.
		parts.push(box.tries[box.tries.length - 1])
	}
	return parts
}

/**
 * What was typed into the box for new tasks and is not on the server yet, one box for each person and list.
 * It survives going to another page, a failed save and a reload.
 */
export function useUnsentTasks(list: MaybeRefOrGetter<number | undefined>) {
	const authStore = useAuthStore()
	const box = computed(() => openBox(`${authStore.identityKey}-${toValue(list) ?? 'home'}`, authStore))

	return {
		typed: computed({
			get: () => box.value.typed,
			set: text => {
				const current = box.value
				const attempt = current.tries.find(item => !onTheirWay.has(item.id) && item.text === current.typed)
				if (attempt && !text.trim()) {
					// Clearing the draft starts a different task.
					current.tries = current.tries.filter(item => item !== attempt)
				} else if (attempt?.tasks?.length === 1 && !text.includes('\n') && !attempt.text.includes('\n')) {
					attempt.text = text
					attempt.edited = true
				}
				current.typed = text
			},
		}),

		/** Empties the box at once and puts back what `send` leaves over, also when the page is gone by then. */
		async handOver(send: (text: string, attempt: SendTry) => Promise<string>) {
			const from = box.value
			const text = from.typed
			const parts = triesFor(from, text)
			from.sending.push(text)
			from.typed = ''
			const left = parts.map(part => part.text)
			let stillSending = text
			// A reload between two parts must not bring back the one that is done.
			const keepOnly = (lines: string) => {
				from.sending[from.sending.indexOf(stillSending)] = lines
				stillSending = lines
			}
			parts.forEach(({id}) => onTheirWay.add(id))
			try {
				// The server puts new tasks on top, so the lowest lines go first.
				for (let index = parts.length - 1; index >= 0; index--) {
					const part = parts[index]
					left[index] = await send(part.text, part)
					keepOnly(below(...left))
					if (left[index] === '') from.tries = from.tries.filter(({id}) => id !== part.id)
					else part.text = left[index]
				}
			} finally {
				parts.forEach(({id}) => onTheirWay.delete(id))
				// First back into the box, so that there is no moment without a copy.
				from.typed = below(...left, from.typed)
				from.sending.splice(from.sending.indexOf(stillSending), 1)
			}
		},
	}
}
