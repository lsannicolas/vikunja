import {beforeEach, expect, it, vi} from 'vitest'
import {flushPromises, mount} from '@vue/test-utils'
import {QueryClient, VueQueryPlugin} from '@tanstack/vue-query'

import {ApiError} from '@/client/problem'
import type {AgentSession} from '@/client/queries/sessions'

const remove = vi.hoisted(() => vi.fn())
vi.mock('@/client/generated/client.gen', () => ({client: {delete: remove}}))
vi.mock('@/message', () => ({error: vi.fn(), success: vi.fn()}))

import SessionCard from './SessionCard.vue'

const session: AgentSession = {
	id: 7, holder: 'Desk · Menu', title: 'Menu', repo: 'sample', branch: 'feat/menu', paths: ['src/menu'],
	thread_url: '', state: 'active', last_heartbeat_at: '2026-01-01T10:00:00Z', expires_at: '2026-01-01T12:00:00Z',
	handoffs: [{id: 1, status: 'open', from_holder: 'Laptop', title: 'Check focus', ask: 'Keep it visible.'}],
}

function mountCard(attachTo?: Element) {
	const client = new QueryClient({defaultOptions: {mutations: {retry: false}}})
	const wrapper = mount(SessionCard, {
		attachTo,
		props: {session, overlap: false},
		global: {plugins: [[VueQueryPlugin, {queryClient: client}]]},
	})
	const press = async (text: string) => {
		await wrapper.findAll('button').find(b => b.text() === text)!.trigger('click')
		await flushPromises()
	}
	return {wrapper, press}
}

it('moves the focus to the list heading once a session has ended', async () => {
	remove.mockResolvedValue({data: undefined})
	document.body.innerHTML = '<div class="sessions"><h1 tabindex="-1">Active</h1><div id="card"></div></div>'
	const {press} = mountCard(document.querySelector('#card')!)
	await press('End session')
	await press('End session')
	expect(document.activeElement?.tagName).toBe('H1')
})

// Braces: a function returned here would run as the test's cleanup.
beforeEach(() => {
	remove.mockReset()
})

it('forces the end only after the server reports open handoffs and the owner confirms', async () => {
	remove.mockRejectedValueOnce(new ApiError({status: 409, detail: 'open handoffs', open_handoffs: [{id: 1}]} as never))
	remove.mockResolvedValueOnce({data: undefined})
	const {wrapper, press} = mountCard()

	await press('End session')
	expect(remove).not.toHaveBeenCalled()
	await press('End session')
	expect(remove).toHaveBeenLastCalledWith({url: '/sessions/7', query: {}})
	expect(wrapper.text()).toContain('still has open handoffs')

	await press('End anyway')
	expect(remove).toHaveBeenLastCalledWith({url: '/sessions/7', query: {force: true}})
})

it('says a failed end where it was pressed, and does not force the retry', async () => {
	remove.mockRejectedValue(new ApiError({status: 500, detail: 'down'}))
	const {wrapper, press} = mountCard()

	await press('End session')
	await press('End session')
	expect(wrapper.text()).toContain('Could not end the session')
	await press('End session')
	expect(remove).toHaveBeenLastCalledWith({url: '/sessions/7', query: {}})
})
