import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {enableAutoUnmount, flushPromises, shallowMount} from '@vue/test-utils'
import {createPinia} from 'pinia'
import {QueryClient, VueQueryPlugin} from '@tanstack/vue-query'

const sdk = vi.hoisted(() => ({patchTasksRead: vi.fn()}))
vi.mock('@/client/generated', () => sdk)
vi.mock('@/message', () => ({error: vi.fn(), success: vi.fn(), translatedError: (key: string) => new Error(key)}))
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
		emits: ['update:modelValue', 'save', 'discard'],
		template: '<div />',
	},
}))

import Editor from '@/components/input/AsyncEditor'
import Description from './Description.vue'

enableAutoUnmount(afterEach)

const DRAFT = 'editorDraft-task-description-5'

function mountDescription() {
	const wrapper = shallowMount(Description, {
		props: {modelValue: {id: 5, project_id: 1, title: 'Task', description: '<p>old</p>'}, canWrite: true},
		global: {
			plugins: [createPinia(), [VueQueryPlugin, {queryClient: new QueryClient()}]],
			mocks: {$t: (key: string) => key},
			config: {errorHandler: () => {}},
			stubs: {Icon: true},
		},
	})
	return {wrapper, editor: wrapper.findComponent(Editor)}
}

function type(editor: ReturnType<typeof mountDescription>['editor'], text: string) {
	// The editor itself keeps the draft.
	localStorage.setItem(DRAFT, text)
	editor.vm.$emit('update:modelValue', text)
}

function edit(text: string) {
	const {editor} = mountDescription()
	type(editor, text)
	editor.vm.$emit('save')
}

const sent = () => sdk.patchTasksRead.mock.calls.map(([{body}]) => body[0].value)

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

describe('Description saves', () => {
	beforeEach(() => {
		localStorage.clear()
		sdk.patchTasksRead.mockReset()
		vi.useFakeTimers()
	})
	afterEach(() => {
		vi.useRealTimers()
	})

	it('sends one text at a time and the newest last, also after leaving', async () => {
		const answers: ((value: unknown) => void)[] = []
		sdk.patchTasksRead.mockImplementation(() => new Promise(resolve => answers.push(resolve)))
		const {wrapper, editor} = mountDescription()
		type(editor, '<p>first</p>')
		editor.vm.$emit('save')
		type(editor, '<p>second</p>')
		editor.vm.$emit('save')
		type(editor, '<p>third</p>')
		wrapper.unmount()
		await vi.advanceTimersByTimeAsync(10)
		expect(sent()).toEqual(['<p>first</p>'])

		answers[0]({data: {id: 5, description: '<p>first</p>'}})
		await vi.advanceTimersByTimeAsync(10)
		expect(sent()).toEqual(['<p>first</p>', '<p>third</p>'])
		expect(localStorage.getItem(DRAFT)).toBe('<p>third</p>')

		answers[1]({data: {id: 5, description: '<p>third</p>'}})
		await vi.advanceTimersByTimeAsync(10)
		expect(localStorage.getItem(DRAFT)).toBeNull()
		expect(sent()).toHaveLength(2)
	})

	it('still sends the newest text when the one before it fails', async () => {
		sdk.patchTasksRead.mockRejectedValueOnce(new Error('Failed to fetch'))
		sdk.patchTasksRead.mockResolvedValue({data: {id: 5, description: '<p>second</p>'}})
		const {editor} = mountDescription()
		type(editor, '<p>first</p>')
		editor.vm.$emit('save')
		type(editor, '<p>second</p>')
		editor.vm.$emit('save')
		await vi.advanceTimersByTimeAsync(10)
		expect(sent()).toEqual(['<p>first</p>', '<p>second</p>'])
	})

	it('sends nothing that Escape threw away and shows the stored text', async () => {
		const {wrapper, editor} = mountDescription()
		type(editor, '<p>thrown away</p>')
		editor.vm.$emit('discard')
		await vi.advanceTimersByTimeAsync(6000)
		expect(editor.props('modelValue')).toBe('<p>old</p>')

		wrapper.unmount()
		await vi.advanceTimersByTimeAsync(10)
		expect(sent()).toEqual([])
	})

	it('goes back to a text that is on its way when Escape is pressed', async () => {
		let answer!: (value: unknown) => void
		sdk.patchTasksRead.mockReturnValueOnce(new Promise(resolve => answer = resolve))
		const {editor} = mountDescription()
		type(editor, '<p>first</p>')
		await vi.advanceTimersByTimeAsync(5000)
		type(editor, '<p>thrown away</p>')
		editor.vm.$emit('discard')
		await vi.advanceTimersByTimeAsync(10)
		expect(editor.props('modelValue')).toBe('<p>first</p>')

		answer({data: {id: 5, description: '<p>first</p>'}})
		await vi.advanceTimersByTimeAsync(6000)
		expect(sent()).toEqual(['<p>first</p>'])
	})

	it('keeps the text Escape went back to until its save has worked', async () => {
		const answers: {resolve: (value: unknown) => void, reject: (cause: Error) => void}[] = []
		sdk.patchTasksRead.mockImplementation(() => new Promise((resolve, reject) => answers.push({resolve, reject})))
		const {wrapper, editor} = mountDescription()
		type(editor, '<p>first</p>')
		editor.vm.$emit('save')
		await vi.advanceTimersByTimeAsync(10)
		type(editor, '<p>thrown away</p>')
		// The editor takes the draft of the edit back before it reports Escape.
		localStorage.removeItem(DRAFT)
		editor.vm.$emit('discard')
		answers[0].reject(new Error('Failed to fetch'))
		await vi.advanceTimersByTimeAsync(10)
		expect(localStorage.getItem(DRAFT)).toBe('<p>first</p>')

		wrapper.unmount()
		await vi.advanceTimersByTimeAsync(10)
		answers[1].resolve({data: {id: 5, description: '<p>first</p>'}})
		await vi.advanceTimersByTimeAsync(10)
		expect(sent()).toEqual(['<p>first</p>', '<p>first</p>'])
		expect(localStorage.getItem(DRAFT)).toBeNull()
	})

	it('says saved only while the saved text is the one on the screen', async () => {
		let answer!: (value: unknown) => void
		sdk.patchTasksRead.mockImplementation(() => new Promise(resolve => answer = resolve))
		const {wrapper, editor} = mountDescription()
		const says = () => wrapper.get('[role=status]').text()
		type(editor, '<p>first</p>')
		editor.vm.$emit('save')
		await vi.advanceTimersByTimeAsync(10)
		type(editor, '<p>first and more</p>')
		answer({data: {id: 5, description: '<p>first</p>'}})
		await vi.advanceTimersByTimeAsync(600)
		expect(says()).toBe('')

		editor.vm.$emit('save')
		await vi.advanceTimersByTimeAsync(10)
		answer({data: {id: 5, description: '<p>first and more</p>'}})
		await vi.advanceTimersByTimeAsync(600)
		expect(says()).toBe('misc.saved')
		type(editor, '<p>first and even more</p>')
		await vi.advanceTimersByTimeAsync(10)
		expect(says()).toBe('')
		// The save on leaving must not stay on its way for the next test.
		editor.vm.$emit('discard')
	})

	it('sends the newest text when the save before it is not answered within a minute', async () => {
		sdk.patchTasksRead.mockImplementationOnce(() => new Promise(() => {}))
		sdk.patchTasksRead.mockResolvedValue({data: {id: 5, description: '<p>second</p>'}})
		const {editor} = mountDescription()
		type(editor, '<p>first</p>')
		editor.vm.$emit('save')
		type(editor, '<p>second</p>')
		editor.vm.$emit('save')
		await vi.advanceTimersByTimeAsync(59_000)
		expect(sent()).toEqual(['<p>first</p>'])

		await vi.advanceTimersByTimeAsync(2000)
		expect(sdk.patchTasksRead.mock.calls[0]![0].signal.aborted).toBe(true)
		expect(sent()).toEqual(['<p>first</p>', '<p>second</p>'])
		expect(localStorage.getItem(DRAFT)).toBeNull()
	})
})
