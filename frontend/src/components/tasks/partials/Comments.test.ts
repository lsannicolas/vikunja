import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {enableAutoUnmount, flushPromises, shallowMount} from '@vue/test-utils'
import {createPinia} from 'pinia'
import {QueryClient, VueQueryPlugin} from '@tanstack/vue-query'

const sdk = vi.hoisted(() => ({
	taskCommentsList: vi.fn(),
	taskCommentsUpdate: vi.fn(),
	taskCommentsCreate: vi.fn(),
}))
vi.mock('@/client/generated', () => sdk)
vi.mock('vuemoji-picker', () => ({VuemojiPicker: {render: () => null}}))
vi.mock('@/message', () => ({error: vi.fn(), success: vi.fn()}))
vi.mock('@/stores/config', () => ({useConfigStore: () => ({task_comments_enabled: true})}))
vi.mock('@/stores/auth', () => ({
	useAuthStore: () => ({
		info: {id: 1, username: 'me'},
		settings: {frontend_settings: {comment_sort_order: 'asc'}},
	}),
}))
vi.mock('vue-i18n', async importOriginal => ({
	...await importOriginal<typeof import('vue-i18n')>(),
	useI18n: () => ({t: (key: string) => key}),
}))

vi.mock('@/components/input/AsyncEditor', () => ({
	default: {
		name: 'Editor',
		props: ['modelValue', 'storageKey', 'fillFromDraft'],
		emits: ['update:modelValue', 'save', 'discard'],
		template: '<div />',
	},
}))

import Editor from '@/components/input/AsyncEditor'
import Comments from './Comments.vue'

enableAutoUnmount(afterEach)

async function mountComments() {
	const wrapper = shallowMount(Comments, {
		props: {taskId: 5, projectId: 1},
		global: {
			plugins: [createPinia(), [VueQueryPlugin, {queryClient: new QueryClient()}]],
			mocks: {$t: (key: string) => key},
			directives: {tooltip: {}},
			stubs: {Icon: true, XButton: true, Modal: true, CustomTransition: {template: '<div><slot/></div>'}},
		},
	})
	await flushPromises()
	const editors = () => wrapper.findAllComponents(Editor)
	return {wrapper, editors}
}

function saves() {
	return sdk.taskCommentsUpdate.mock.calls.map(([{path, body}]) => [path.commentid, body.comment])
}

describe('Comments', () => {
	beforeEach(() => {
		localStorage.clear()
		Object.values(sdk).forEach(mock => mock.mockReset())
		sdk.taskCommentsList.mockResolvedValue({
			data: {
				items: [
					{id: 1, comment: 'one', author: {id: 1}, reactions: {}},
					{id: 2, comment: 'two', author: {id: 1}, reactions: {}},
				],
				total: 2,
				total_pages: 1,
			},
		})
		sdk.taskCommentsUpdate.mockImplementation(async ({path, body}) => ({data: {id: path.commentid, comment: body.comment}}))
	})

	it('saves the first comment too when a second one is edited right after it', async () => {
		vi.useFakeTimers()
		try {
			const {editors} = await mountComments()
			editors()[0].vm.$emit('update:modelValue', 'one more')
			await vi.advanceTimersByTimeAsync(1000)
			editors()[1].vm.$emit('update:modelValue', 'two more')
			await vi.advanceTimersByTimeAsync(6000)
			expect(saves()).toEqual([[1, 'one more'], [2, 'two more']])
		} finally {
			vi.useRealTimers()
		}
	})

	it('saves every edited comment on leaving, also one whose save failed', async () => {
		const {wrapper, editors} = await mountComments()
		sdk.taskCommentsUpdate.mockRejectedValueOnce(new Error('Failed to fetch'))
		editors()[0].vm.$emit('update:modelValue', 'one more')
		editors()[0].vm.$emit('save')
		await flushPromises()
		editors()[1].vm.$emit('update:modelValue', 'two more')
		sdk.taskCommentsUpdate.mockClear()

		wrapper.unmount()
		await flushPromises()

		expect(saves()).toEqual([[1, 'one more'], [2, 'two more']])
	})

	it('sends one version of a comment at a time, each comment on its own', async () => {
		const answers: ((value: unknown) => void)[] = []
		sdk.taskCommentsUpdate.mockImplementation(() => new Promise(resolve => answers.push(resolve)))
		const {wrapper, editors} = await mountComments()
		for (const text of ['one more', 'one and more']) {
			editors()[0].vm.$emit('update:modelValue', text)
			editors()[0].vm.$emit('save')
		}
		editors()[1].vm.$emit('update:modelValue', 'two more')
		wrapper.unmount()
		await flushPromises()
		expect(saves()).toEqual([[1, 'one more'], [2, 'two more']])

		answers[0]({data: {id: 1, comment: 'one more'}})
		await flushPromises()
		expect(saves()).toEqual([[1, 'one more'], [2, 'two more'], [1, 'one and more']])
		answers[1]({data: {id: 2, comment: 'two more'}})
		answers[2]({data: {id: 1, comment: 'one and more'}})
		await flushPromises()
		expect(saves()).toHaveLength(3)
	})

	it('sends nothing of a comment that Escape threw away', async () => {
		const {wrapper, editors} = await mountComments()
		editors()[0].vm.$emit('update:modelValue', 'thrown away')
		editors()[0].vm.$emit('discard')
		await flushPromises()
		expect(editors()[0].props('modelValue')).toBe('one')

		wrapper.unmount()
		await flushPromises()
		expect(saves()).toEqual([])
	})

	it('keeps a draft of an edited comment until it is saved', async () => {
		const {wrapper, editors} = await mountComments()
		const keys = editors().map(editor => editor.props('storageKey'))
		expect(new Set(keys).size).toBe(3)
		expect(editors().map(editor => editor.props('fillFromDraft') ?? false)).toEqual([false, false, true])
		const draft = `editorDraft-${keys[0]}`

		sdk.taskCommentsUpdate.mockRejectedValueOnce(new Error('Failed to fetch'))
		localStorage.setItem(draft, 'one more')
		editors()[0].vm.$emit('update:modelValue', 'one more')
		editors()[0].vm.$emit('save')
		await flushPromises()
		expect(localStorage.getItem(draft)).toBe('one more')

		wrapper.unmount()
		await flushPromises()
		expect(localStorage.getItem(draft)).toBeNull()
	})

	it('keeps the text Escape went back to until its save has worked', async () => {
		let fail!: (cause: Error) => void
		sdk.taskCommentsUpdate.mockReturnValueOnce(new Promise((_, reject) => fail = reject))
		const {wrapper, editors} = await mountComments()
		const draft = `editorDraft-${editors()[0].props('storageKey')}`
		editors()[0].vm.$emit('update:modelValue', 'one more')
		editors()[0].vm.$emit('save')
		editors()[0].vm.$emit('update:modelValue', 'thrown away')
		editors()[0].vm.$emit('discard')
		await flushPromises()
		expect(editors()[0].props('modelValue')).toBe('one more')
		fail(new Error('Failed to fetch'))
		await flushPromises()
		expect(localStorage.getItem(draft)).toBe('one more')

		wrapper.unmount()
		await flushPromises()
		expect(saves()).toEqual([[1, 'one more'], [1, 'one more']])
		expect(localStorage.getItem(draft)).toBeNull()
	})

	it('says saved only while the saved text is the one on the screen', async () => {
		let answer!: (value: unknown) => void
		sdk.taskCommentsUpdate.mockImplementation(() => new Promise(resolve => answer = resolve))
		const {wrapper, editors} = await mountComments()
		editors()[0].vm.$emit('update:modelValue', 'one more')
		editors()[0].vm.$emit('save')
		await flushPromises()
		editors()[0].vm.$emit('update:modelValue', 'one and more')
		answer({data: {id: 1, comment: 'one more'}})
		await flushPromises()
		expect(wrapper.text()).not.toContain('misc.saved')

		editors()[0].vm.$emit('save')
		await flushPromises()
		answer({data: {id: 1, comment: 'one and more'}})
		await flushPromises()
		expect(wrapper.text()).toContain('misc.saved')
		editors()[0].vm.$emit('update:modelValue', 'one and even more')
		await flushPromises()
		expect(wrapper.text()).not.toContain('misc.saved')
		editors()[0].vm.$emit('discard')
	})

	it('forgets the draft of a posted comment, not what was typed since', async () => {
		sdk.taskCommentsCreate.mockResolvedValue({data: {id: 3, comment: 'new'}})
		const {editors} = await mountComments()
		const box = editors()[2]
		localStorage.setItem('editorDraft-task-comment-5', 'new')
		box.vm.$emit('update:modelValue', 'new')
		box.vm.$emit('save')
		await flushPromises()
		expect(localStorage.getItem('editorDraft-task-comment-5')).toBeNull()

		box.vm.$emit('update:modelValue', 'second')
		box.vm.$emit('save')
		localStorage.setItem('editorDraft-task-comment-5', 'second and more')
		await flushPromises()
		expect(localStorage.getItem('editorDraft-task-comment-5')).toBe('second and more')
	})
})
