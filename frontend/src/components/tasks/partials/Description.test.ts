import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {enableAutoUnmount, flushPromises, shallowMount} from '@vue/test-utils'
import {createPinia} from 'pinia'
import {QueryClient, VueQueryPlugin} from '@tanstack/vue-query'

const sdk = vi.hoisted(() => ({patchTasksRead: vi.fn()}))
vi.mock('@/client/generated', () => sdk)
const message = vi.hoisted(() => ({error: vi.fn(), success: vi.fn(), translatedError: (key: string) => new Error(key)}))
vi.mock('@/message', () => message)
const leaving = vi.hoisted(() => ({guard: async (): Promise<unknown> => undefined}))
vi.mock('vue-router', async importOriginal => ({
	...(await importOriginal<typeof import('vue-router')>()),
	onBeforeRouteLeave: (guard: () => Promise<unknown>) => { leaving.guard = guard },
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

import {ApiError} from '@/client/problem'
import Editor from '@/components/input/AsyncEditor'
import {useAuthStore} from '@/stores/auth'
import Description from './Description.vue'

enableAutoUnmount(afterEach)

const DRAFT = 'editorDraft-task-description-1:1-5'
const DRAFT_BASE = 'editorDraftBase-task-description-1:1-5'

function mountDescription(description = '<p>old</p>', person = 1) {
	const pinia = createPinia()
	useAuthStore(pinia).setSession({id: person, type: 1, exp: 0})
	const wrapper = shallowMount(Description, {
		props: {modelValue: {id: 5, project_id: 1, title: 'Task', description}, canWrite: true},
		global: {
			plugins: [pinia, [VueQueryPlugin, {queryClient: new QueryClient()}]],
			mocks: {$t: (key: string) => key},
			config: {errorHandler: () => {}},
			stubs: {
				Icon: true,
				Message: {template: '<div class="message"><slot /></div>'},
				XButton: {template: '<button><slot /></button>'},
			},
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
		expect(sdk.patchTasksRead.mock.calls[0]![0].body).toEqual([
			{op: 'add', path: '/description', value: '<p>new</p>'},
			{op: 'add', path: '/description_base', value: '<p>old</p>'},
		])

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

describe('Description draft of a person', () => {
	beforeEach(() => localStorage.clear())

	const texts = (person: number) => {
		const {wrapper} = mountDescription('<p>newer</p>', person)
		return wrapper.findAllComponents(Editor).map(item => item.props('modelValue'))
	}

	it('is shown to that person only', () => {
		localStorage.setItem(DRAFT, '<p>secret</p>')
		localStorage.setItem(DRAFT_BASE, '<p>old</p>')

		expect(texts(2)).toEqual(['<p>newer</p>'])
		expect(localStorage.getItem(DRAFT)).toBe('<p>secret</p>')
		expect(texts(1)).toEqual(['<p>newer</p>', '<p>secret</p>'])
	})

	it('is deleted and never shown when it does not say whose it is', () => {
		for (const key of ['editorDraft-task-description-5', 'editorDraft-task-description-6']) localStorage.setItem(key, '<p>whose</p>')
		localStorage.setItem('editorDraftBase-task-description-5', '<p>old</p>')
		localStorage.setItem('editorDraft-task-comment-5', '<p>comment</p>')

		expect(texts(1)).toEqual(['<p>newer</p>'])
		expect(Object.keys(localStorage)).toEqual(['editorDraft-task-comment-5'])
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

// A server that refuses a text typed on another one than it holds, as pkg/models/task_description_base.go does.
describe('Description changed on another device', () => {
	let holds: string

	const op = (body: {path: string, value: string}[], path: string) => body.find(item => item.path === path)!.value
	function answer({body}: {body: {path: string, value: string}[]}) {
		const text = op(body, '/description')
		if (holds !== op(body, '/description_base') && holds !== text) throw new ApiError({
			status: 409,
			detail: 'changed',
			code: 4043,
			details: {id: 5, description: holds},
		})
		holds = text
		return {data: {id: 5, description: text}}
	}

	beforeEach(() => {
		localStorage.clear()
		message.error.mockClear()
		holds = '<p>old</p>'
		sdk.patchTasksRead.mockReset()
		sdk.patchTasksRead.mockImplementation(async request => answer(request))
	})

	const button = (wrapper: ReturnType<typeof mountDescription>['wrapper'], text: string) =>
		wrapper.findAll('button').find(item => item.text() === `task.description.${text}`)!
	// The editor of the person's own text. The other one only shows what is stored.
	const box = (wrapper: ReturnType<typeof mountDescription>['wrapper']) =>
		wrapper.getComponent('.tiptap__task-description') as unknown as ReturnType<typeof mountDescription>['editor']
	const isAsking = (wrapper: ReturnType<typeof mountDescription>['wrapper']) => wrapper.find('.description-conflict').exists()

	async function bothTyped() {
		const mounted = mountDescription()
		type(mounted.editor, '<p>old laptop</p>')
		holds = '<p>old phone</p>'
		mounted.editor.vm.$emit('save')
		await flushPromises()
		return mounted
	}

	it('stops the save and shows both texts', async () => {
		const {wrapper} = await bothTyped()

		expect(holds).toBe('<p>old phone</p>')
		expect(wrapper.findAllComponents(Editor).map(item => item.props('modelValue')))
			.toEqual(['<p>old phone</p>', '<p>old laptop</p>'])
		expect(localStorage.getItem(DRAFT)).toBe('<p>old laptop</p>')
		expect(message.error).not.toHaveBeenCalled()
	})

	it.each([
		['keepBoth', '<p>old phone</p><p>old laptop</p>'],
		['keepMine', '<p>old laptop</p>'],
		['keepSaved', '<p>old phone</p>'],
	])('stores what the person chose: %s', async (choice, text) => {
		const {wrapper} = await bothTyped()

		await button(wrapper, choice).trigger('click')
		await flushPromises()

		expect(holds).toBe(text)
		expect(box(wrapper).props('modelValue')).toBe(text)
		expect(isAsking(wrapper)).toBe(false)
		expect(localStorage.getItem(DRAFT)).toBeNull()
		expect(localStorage.getItem(DRAFT_BASE)).toBeNull()
	})

	it('asks again when the text changes once more before the choice', async () => {
		const {wrapper} = await bothTyped()
		holds = '<p>third</p>'

		await button(wrapper, 'keepBoth').trigger('click')
		await flushPromises()

		expect(holds).toBe('<p>third</p>')
		expect(isAsking(wrapper)).toBe(true)
		expect(box(wrapper).props('modelValue')).toBe('<p>old phone</p><p>old laptop</p>')
	})

	describe('and once more while both texts are shown', () => {
		async function thirdSaved() {
			const mounted = await bothTyped()
			holds = '<p>third</p>'
			// The page got the focus back and loaded the task again.
			await mounted.wrapper.setProps({modelValue: {id: 5, project_id: 1, title: 'Task', description: holds}})
			return mounted
		}

		it.each([
			['keepBoth', '<p>third</p><p>old laptop</p>'],
			['keepMine', '<p>old laptop</p>'],
		])('shows the third text and asks again: %s', async (choice, text) => {
			const {wrapper} = await thirdSaved()
			await button(wrapper, choice).trigger('click')
			await flushPromises()

			expect(holds).toBe('<p>third</p>')
			expect(wrapper.findAllComponents(Editor).map(item => item.props('modelValue')))
				.toEqual(['<p>third</p>', '<p>old laptop</p>'])

			await button(wrapper, choice).trigger('click')
			await flushPromises()
			expect(holds).toBe(text)
			expect(isAsking(wrapper)).toBe(false)
		})

		it('takes the third text and sends nothing: keepSaved', async () => {
			const {wrapper} = await thirdSaved()
			sdk.patchTasksRead.mockClear()
			await button(wrapper, 'keepSaved').trigger('click')
			await flushPromises()

			expect(sdk.patchTasksRead).not.toHaveBeenCalled()
			expect(holds).toBe('<p>third</p>')
			expect(box(wrapper).props('modelValue')).toBe('<p>third</p>')
			expect(isAsking(wrapper)).toBe(false)
			expect(localStorage.getItem(DRAFT)).toBeNull()
		})
	})

	it('keeps what is typed and what Escape would drop while both texts are shown', async () => {
		const {wrapper} = await bothTyped()
		type(box(wrapper), '<p>old laptop and more</p>')
		localStorage.removeItem(DRAFT)
		box(wrapper).vm.$emit('discard')
		await flushPromises()

		expect(box(wrapper).props('modelValue')).toBe('<p>old laptop and more</p>')
		expect(localStorage.getItem(DRAFT)).toBe('<p>old laptop and more</p>')
		expect(isAsking(wrapper)).toBe(true)
	})

	it('keeps typed words when the task is loaded again, and still knows what they were typed on', async () => {
		const {wrapper, editor} = mountDescription()
		type(editor, '<p>old laptop</p>')
		holds = '<p>old phone</p>'
		await wrapper.setProps({modelValue: {id: 5, project_id: 1, title: 'Task', description: holds}})
		expect(box(wrapper).props('modelValue')).toBe('<p>old laptop</p>')

		box(wrapper).vm.$emit('save')
		await flushPromises()
		expect(holds).toBe('<p>old phone</p>')
		expect(isAsking(wrapper)).toBe(true)
	})

	it('shows a newer text when nothing was typed, and saves on top of it', async () => {
		const {wrapper, editor} = mountDescription()
		holds = '<p>old phone</p>'
		await wrapper.setProps({modelValue: {id: 5, project_id: 1, title: 'Task', description: holds}})
		expect(editor.props('modelValue')).toBe('<p>old phone</p>')

		type(editor, '<p>old phone laptop</p>')
		editor.vm.$emit('save')
		await flushPromises()
		expect(holds).toBe('<p>old phone laptop</p>')
	})

	it('takes a text for its own when only the answer was lost', async () => {
		const {wrapper, editor} = mountDescription()
		sdk.patchTasksRead.mockImplementationOnce(async request => {
			answer(request)
			throw new Error('Failed to fetch')
		})
		type(editor, '<p>old first</p>')
		editor.vm.$emit('save')
		await flushPromises()
		type(editor, '<p>old first second</p>')
		editor.vm.$emit('save')
		await flushPromises()

		expect(holds).toBe('<p>old first second</p>')
		expect(isAsking(wrapper)).toBe(false)
	})

	it('sends an old text again after a lost answer, since the server may hold the new one', async () => {
		const {wrapper, editor} = mountDescription()
		sdk.patchTasksRead.mockImplementationOnce(async request => {
			answer(request)
			throw new Error('Failed to fetch')
		})
		type(editor, '<p>old first</p>')
		editor.vm.$emit('save')
		await flushPromises()
		type(editor, '<p>old</p>')
		editor.vm.$emit('save')
		await flushPromises()

		expect(holds).toBe('<p>old</p>')
		expect(isAsking(wrapper)).toBe(false)
	})

	it('stays on the page once to show both, then lets the person go with the text kept', async () => {
		const {wrapper, editor} = mountDescription()
		type(editor, '<p>old laptop</p>')
		holds = '<p>old phone</p>'

		expect(await leaving.guard()).toBe(false)
		await flushPromises()
		expect(isAsking(wrapper)).toBe(true)
		expect(await leaving.guard()).toBe(true)
	})

	it('shows both when a text left behind is opened again after the task changed', async () => {
		const {wrapper, editor} = mountDescription()
		type(editor, '<p>old laptop</p>')
		holds = '<p>old phone</p>'
		wrapper.unmount()
		await flushPromises()
		expect(message.error).toHaveBeenCalledWith({message: 'task.description.changedElsewhereLeft'})

		// First what the page still remembers, then what the server has.
		const again = mountDescription('<p>old</p>').wrapper
		expect(isAsking(again)).toBe(false)
		await again.setProps({modelValue: {id: 5, project_id: 1, title: 'Task', description: holds}})
		await flushPromises()
		expect(isAsking(again)).toBe(true)
		expect(box(again).props('modelValue')).toBe('<p>old laptop</p>')

		await button(again, 'keepBoth').trigger('click')
		await flushPromises()
		expect(holds).toBe('<p>old phone</p><p>old laptop</p>')
	})
})
