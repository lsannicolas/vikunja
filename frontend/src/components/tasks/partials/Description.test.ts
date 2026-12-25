import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {enableAutoUnmount, flushPromises, shallowMount} from '@vue/test-utils'
import {createPinia} from 'pinia'
import {QueryClient, VueQueryPlugin} from '@tanstack/vue-query'

const sdk = vi.hoisted(() => ({patchTasksRead: vi.fn()}))
vi.mock('@/client/generated', () => sdk)
vi.mock('@/message', () => ({error: vi.fn(), success: vi.fn()}))
vi.mock('vue-router', async importOriginal => ({
	...(await importOriginal<typeof import('vue-router')>()),
	onBeforeRouteLeave: vi.fn(),
}))
vi.mock('vue-i18n', async importOriginal => ({
	...await importOriginal<typeof import('vue-i18n')>(),
	useI18n: () => ({t: (key: string) => key}),
}))
vi.mock('@/components/input/AsyncEditor', () => ({
	default: {
		name: 'Editor',
		props: ['modelValue'],
		emits: ['update:modelValue', 'save'],
		template: '<div />',
	},
}))

import Editor from '@/components/input/AsyncEditor'
import Description from './Description.vue'

enableAutoUnmount(afterEach)

const DRAFT = 'editorDraft-task-description-5'

function edit(text: string) {
	const wrapper = shallowMount(Description, {
		props: {modelValue: {id: 5, project_id: 1, title: 'Task', description: '<p>old</p>'}, canWrite: true},
		global: {
			plugins: [createPinia(), [VueQueryPlugin, {queryClient: new QueryClient()}]],
			mocks: {$t: (key: string) => key},
			config: {errorHandler: () => {}},
			stubs: {Icon: true},
		},
	})
	const editor = wrapper.findComponent(Editor)
	// The editor itself keeps the draft.
	localStorage.setItem(DRAFT, text)
	editor.vm.$emit('update:modelValue', text)
	editor.vm.$emit('save')
}

describe('Description draft', () => {
	beforeEach(() => {
		localStorage.clear()
		sdk.patchTasksRead.mockReset()
	})

	it('stays when the save fails', async () => {
		sdk.patchTasksRead.mockRejectedValue(new Error('Failed to fetch'))
		edit('<p>new</p>')
		await flushPromises()
		expect(localStorage.getItem(DRAFT)).toBe('<p>new</p>')
	})

	it('goes once that text is saved, but not what was typed since', async () => {
		let answer!: (value: unknown) => void
		sdk.patchTasksRead.mockReturnValueOnce(new Promise(resolve => answer = resolve))
		edit('<p>new</p>')
		await flushPromises()
		expect(sdk.patchTasksRead.mock.calls[0]![0].body).toEqual([{op: 'add', path: '/description', value: '<p>new</p>'}])

		localStorage.setItem(DRAFT, '<p>new and more</p>')
		answer({data: {id: 5, description: '<p>new</p>'}})
		await flushPromises()
		expect(localStorage.getItem(DRAFT)).toBe('<p>new and more</p>')

		sdk.patchTasksRead.mockResolvedValue({data: {id: 5, description: '<p>newer</p>'}})
		edit('<p>newer</p>')
		await flushPromises()
		expect(localStorage.getItem(DRAFT)).toBeNull()
	})
})
