import {beforeEach, describe, expect, it, vi} from 'vitest'
import {flushPromises, shallowMount} from '@vue/test-utils'
import {QueryClient, VueQueryPlugin} from '@tanstack/vue-query'

const sdk = vi.hoisted(() => ({patchTasksRead: vi.fn()}))
vi.mock('@/client/generated', () => sdk)
vi.mock('@/message', () => ({error: vi.fn(), success: vi.fn()}))
vi.mock('vue-router', async importOriginal => ({
	...(await importOriginal<typeof import('vue-router')>()),
	useRouter: () => ({}),
}))
vi.mock('vue-i18n', async importOriginal => ({
	...await importOriginal<typeof import('vue-i18n')>(),
	useI18n: () => ({t: (key: string) => key}),
}))

import Heading from './Heading.vue'

const task = (title: string) => ({id: 5, title, hex_color: ''})

function mountHeading() {
	return shallowMount(Heading, {
		props: {task: task('Old'), canWrite: true, hasClose: false},
		global: {
			plugins: [[VueQueryPlugin, {queryClient: new QueryClient()}]],
			mocks: {$t: (key: string) => key},
			stubs: {Icon: true},
		},
	})
}

describe('Heading', () => {
	beforeEach(() => {
		sdk.patchTasksRead.mockReset()
	})

	it('keeps a half-typed title when the task is loaded again, and saves it', async () => {
		sdk.patchTasksRead.mockResolvedValue({data: task('Old and mine')})
		const wrapper = mountHeading()
		const title = wrapper.get('h1')
		title.element.textContent = 'Old and mine'
		await title.trigger('input')

		await wrapper.setProps({task: task('From the phone')})
		expect(title.text()).toBe('Old and mine')

		await title.trigger('blur')
		await flushPromises()
		await wrapper.setProps({task: task('Old and mine')})
		expect(sdk.patchTasksRead.mock.calls[0]![0].body).toEqual([{op: 'add', path: '/title', value: 'Old and mine'}])
		expect(title.text()).toBe('Old and mine')
	})

	it('follows a title from another device when nothing was typed or Escape took it back', async () => {
		const wrapper = mountHeading()
		const title = wrapper.get('h1')
		await wrapper.setProps({task: task('From the phone')})
		expect(title.text()).toBe('From the phone')

		title.element.textContent = 'Thrown away'
		await title.trigger('input')
		await wrapper.setProps({task: task('Once more')})
		await title.trigger('keydown', {key: 'Escape'})
		expect(title.text()).toBe('Once more')
	})
})
