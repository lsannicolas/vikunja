import {beforeEach, describe, expect, it, vi} from 'vitest'
import {createPinia, setActivePinia} from 'pinia'

import {useAuthStore} from '@/stores/auth'
import {forgetUnsentTasks, useUnsentTasks} from './useUnsentTasks'

const signIn = (id: number) => useAuthStore().setSession({id, type: 1, exp: 0})

describe('Unsent tasks and the person', () => {
	beforeEach(() => {
		forgetUnsentTasks()
		localStorage.clear()
		setActivePinia(createPinia())
		signIn(1)
	})

	function sendUnanswered() {
		const {typed, handOver} = useUnsentTasks(1)
		typed.value = 'secret'
		let fail!: (cause: Error) => void
		const sending = handOver(() => new Promise((_resolve, reject) => { fail = reject }))
		return async () => {
			fail(new Error('Failed to fetch'))
			await sending.catch(() => {})
		}
	}

	it('writes nothing for a request that ends after signing out', async () => {
		const end = sendUnanswered()
		expect(JSON.stringify(localStorage)).toContain('secret')

		// As the auth store does it.
		useAuthStore().setSession(null)
		localStorage.clear()
		await end()

		expect(localStorage).toHaveLength(0)
		signIn(1)
		expect(useUnsentTasks(1).typed.value).toBe('')
	})

	it('writes nothing for a request that ends once another person is there', async () => {
		const end = sendUnanswered()
		signIn(2)
		localStorage.clear()
		await end()

		expect(useUnsentTasks(1).typed.value).toBe('')
		expect(localStorage).toHaveLength(0)
	})

	it('has the lines again when the session only ran out', async () => {
		const end = sendUnanswered()
		useAuthStore().setSession(null)
		await end()

		signIn(1)
		expect(useUnsentTasks(1).typed.value).toBe('secret')
	})

	it('no longer holds the lines that are done while older ones are still on their way', async () => {
		const {typed, handOver} = useUnsentTasks(1)
		typed.value = 'older'
		await handOver(async text => text)
		typed.value = 'older\nnewer'

		const sent: string[] = []
		let answer!: (left: string) => void
		const sending = handOver(text => {
			sent.push(text)
			return text === 'newer' ? Promise.resolve('') : new Promise(resolve => { answer = resolve })
		})
		await vi.waitFor(() => expect(sent).toEqual(['newer', 'older']))
		expect(localStorage.getItem('unsentTasks-1:1-1')).toBe('older')

		answer('')
		await sending
		expect(localStorage).toHaveLength(0)
	})
})
