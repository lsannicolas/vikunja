import {createPinia, disposePinia, setActivePinia} from 'pinia'
import {reactive} from 'vue'
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {useRecentTasksStore} from './recentTasks'

const auth = reactive({authUser: true, identityKey: '1:1'})
vi.mock('./auth', () => ({useAuthStore: () => auth}))
vi.mock('./config', () => ({useConfigStore: () => ({apiBase: 'local'})}))

describe('recent tasks', () => {
	let pinia: ReturnType<typeof createPinia>
	beforeEach(() => {
		pinia = createPinia()
		setActivePinia(pinia)
		auth.authUser = true
		auth.identityKey = '1:1'
	})
	afterEach(() => {
		disposePinia(pinia)
		vi.restoreAllMocks()
		localStorage.clear()
	})

	it('keeps only ids, separates accounts and skips public shares', () => {
		const recent = useRecentTasksStore()
		for (const id of [1, 2, 3, 4, 5, 6, 3]) recent.open(id)
		expect(localStorage.getItem('recentTasks:local:1:1')).toBe('[3,6,5,4,2]')
		auth.identityKey = '2:1'
		expect(recent.ids).toEqual([])
		recent.open(8)
		auth.authUser = false
		recent.open(9)
		expect(recent.ids).toEqual([])
		auth.identityKey = '1:1'
		auth.authUser = true
		expect(recent.ids).toEqual([3, 6, 5, 4, 2])
	})

	it('reads another tab’s latest visit before writing and follows its removal and sign-out', () => {
		const recent = useRecentTasksStore()
		recent.open(1)
		const key = 'recentTasks:local:1:1'
		localStorage.setItem(key, '[2,1]')
		recent.open(3)
		expect(recent.ids).toEqual([3, 2, 1])
		localStorage.setItem(key, '[3,1]')
		window.dispatchEvent(new StorageEvent('storage', {key}))
		expect(recent.ids).toEqual([3, 1])
		localStorage.clear()
		window.dispatchEvent(new StorageEvent('storage'))
		expect(recent.ids).toEqual([])
	})

	it('falls back to this tab until sign-out if writes fail', () => {
		vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('quota') })
		const recent = useRecentTasksStore()
		recent.open(1)
		recent.open(2)
		recent.forget(2)
		expect(recent.ids).toEqual([1])
		auth.authUser = false
		expect(recent.ids).toEqual([])
	})

	it('discards corrupt or invalid entries before making queries', () => {
		const key = 'recentTasks:local:1:1'
		localStorage.setItem(key, 'oops')
		const recent = useRecentTasksStore()
		expect(recent.ids).toEqual([])
		localStorage.setItem(key, '[0,"2",2,2,-1,3.1,null]')
		recent.open(5)
		expect(recent.ids).toEqual([5, 2])
	})
})
