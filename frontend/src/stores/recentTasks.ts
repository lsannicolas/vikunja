import {computed, ref, watch} from 'vue'
import {defineStore} from 'pinia'
import {useEventListener} from '@vueuse/core'
import {useAuthStore} from './auth'
import {useConfigStore} from './config'

const limit = 5

// Persist only ids. Titles come from the signed-in user's task queries.
export const useRecentTasksStore = defineStore('recentTasks', () => {
	const auth = useAuthStore()
	const config = useConfigStore()
	const key = computed(() => auth.authUser ? `recentTasks:${config.apiBase}:${auth.identityKey}` : null)
	const ids = ref<number[]>([])
	let memoryOnly = false

	function read() {
		if (!key.value) return []
		if (memoryOnly) return ids.value
		try {
			const stored: unknown = JSON.parse(localStorage.getItem(key.value) ?? '[]')
			if (Array.isArray(stored)) {
				return [...new Set(stored.filter((id): id is number => Number.isSafeInteger(id) && id > 0))].slice(0, limit)
			}
		} catch {
			// A damaged entry or a browser that denies storage starts with an empty list.
		}
		return []
	}

	watch(key, () => {
		memoryOnly = false
		ids.value = read()
	}, {immediate: true, flush: 'sync'})

	useEventListener(window, 'storage', event => {
		if (event.key === null) ids.value = [] // Sign-out clears localStorage in the other tab.
		else if (event.key === key.value) ids.value = read()
	})

	function update(id: number, opened: boolean) {
		if (!key.value) return
		// Read again in case another tab has written before its storage event arrives.
		const next = read().filter(other => other !== id)
		if (opened) next.unshift(id)
		ids.value = next.slice(0, limit)
		try {
			localStorage.setItem(key.value, JSON.stringify(ids.value))
		} catch {
			memoryOnly = true
		}
	}

	return {
		ids,
		open: (id: number) => update(id, true),
		forget: (id: number) => update(id, false),
	}
})
