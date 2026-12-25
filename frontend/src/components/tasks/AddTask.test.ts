import {beforeEach, describe, expect, it, vi} from 'vitest'
import {flushPromises, shallowMount} from '@vue/test-utils'
import {createPinia} from 'pinia'
import {QueryClient, VueQueryPlugin} from '@tanstack/vue-query'

const sdk = vi.hoisted(() => ({
	tasksBulkCreate: vi.fn(),
	tasksRelationsCreate: vi.fn(),
	labelsList: vi.fn(),
	labelsCreate: vi.fn(),
	taskLabelsCreate: vi.fn(),
	projectsList: vi.fn(),
}))
vi.mock('@/client/generated', () => sdk)
const message = vi.hoisted(() => ({
	error: vi.fn(),
	success: vi.fn(),
	translatedError: (key: string) => new Error(key),
}))
vi.mock('@/message', () => message)
vi.mock('vue-router', async importOriginal => ({
	...(await importOriginal<typeof import('vue-router')>()),
	useRouter: () => ({currentRoute: {value: {params: {projectId: '1'}}}}),
}))
vi.mock('vue-i18n', async importOriginal => ({
	...await importOriginal<typeof import('vue-i18n')>(),
	useI18n: () => ({t: (key: string) => key}),
}))

import AddTask from './AddTask.vue'
import {queryClient as appQueryClient} from '@/client/queryClient'

// What was typed stays with its list, so every test takes a list of its own.
let nextList = 1
function mountBox(projectId = nextList++) {
	return shallowMount(AddTask, {
		props: {projectId},
		global: {
			plugins: [createPinia(), [VueQueryPlugin, {queryClient: new QueryClient()}]],
			mocks: {$t: (key: string) => key},
			directives: {focus: {}},
			stubs: {Icon: true, XButton: true},
		},
	})
}

type Box = ReturnType<typeof mountBox>

async function add(box: Box, text: string) {
	await box.get('textarea').setValue(text)
	await box.get('textarea').trigger('keydown', {key: 'Enter'})
}

const typed = (box: Box) => box.get('textarea').element.value

// The server answers with the tasks in the order they were sent.
let nextId = 1
function createAll({body}: {body: {tasks: {title: string}[]}}) {
	return {data: {tasks: body.tasks.map(({title}) => ({id: nextId++, title, project_id: 1}))}}
}

describe('AddTask', () => {
	beforeEach(() => {
		nextId = 1
		appQueryClient.clear()
		message.error.mockClear()
		Object.values(sdk).forEach(mock => mock.mockReset())
		sdk.labelsList.mockResolvedValue({data: {items: [], total_pages: 1}})
		sdk.projectsList.mockResolvedValue({data: {items: [], total_pages: 1}})
		sdk.taskLabelsCreate.mockResolvedValue({data: {}})
		sdk.tasksRelationsCreate.mockResolvedValue({data: {}})
		sdk.tasksBulkCreate.mockImplementation(async input => createAll(input))
	})

	it('empties the box at once and adds one task while a new label is still saving', async () => {
		let labelSaved!: (value: unknown) => void
		sdk.labelsCreate.mockReturnValue(new Promise(resolve => labelSaved = resolve))
		const box = mountBox()

		await add(box, 'Buy milk *Shop')
		await flushPromises()
		expect(typed(box)).toBe('')

		await add(box, 'Buy milk *Shop')
		await box.get('textarea').setValue('Next one')
		labelSaved({data: {id: 9, title: 'Shop'}})
		await flushPromises()

		expect(sdk.tasksBulkCreate).toHaveBeenCalledOnce()
		expect(typed(box)).toBe('Next one')
	})

	it('puts a failed task back above what was typed since', async () => {
		let fail!: (cause: unknown) => void
		sdk.tasksBulkCreate.mockReturnValue(new Promise((_resolve, reject) => fail = reject))
		const box = mountBox()

		await add(box, 'Buy milk')
		await box.get('textarea').setValue('Next one')
		fail(new Error('Failed to fetch'))
		await flushPromises()

		expect(typed(box)).toBe('Buy milk\nNext one')
		expect(message.error).toHaveBeenCalled()
	})

	it('puts back only the lines that were not created', async () => {
		const lines = Array.from({length: 120}, (_, index) => `Task ${index}`)
		sdk.tasksBulkCreate
			.mockImplementationOnce(async input => createAll(input))
			.mockRejectedValue(new Error('Failed to fetch'))
		const box = mountBox()

		await add(box, lines.join('\n'))
		await flushPromises()

		// The last batch is sent first, so that the list ends up in the typed order.
		expect(typed(box)).toBe(lines.slice(0, 100).join('\n'))
	})

	it('puts subtasks with the same name under their own parents', async () => {
		const box = mountBox()

		await add(box, 'One\n  Test\nTwo\n  Test')
		await flushPromises()

		expect(sdk.tasksRelationsCreate.mock.calls.map(([{path, body}]) => [path.task, body.other_task_id])).toEqual([
			[2, 1],
			[4, 3],
		])
	})

	it('keeps what is typed for the list it was typed in', async () => {
		const box = mountBox(100)
		await box.get('textarea').setValue('Half a tas')
		box.unmount()

		expect(typed(mountBox(101))).toBe('')
		expect(typed(mountBox(100))).toBe('Half a tas')
	})

	it('puts a failed task back into the box of its list, also when that was left or opened again meanwhile', async () => {
		let fail!: (cause: unknown) => void
		sdk.tasksBulkCreate.mockReturnValue(new Promise((_resolve, reject) => fail = reject))
		const left = mountBox(102)
		await add(left, 'Buy milk')
		left.unmount()

		const again = mountBox(102)
		expect(typed(again)).toBe('')
		await again.get('textarea').setValue('Next one')
		fail(new Error('Failed to fetch'))
		await flushPromises()

		expect(typed(again)).toBe('Buy milk\nNext one')
	})

	it('holds a copy in the browser until the server has the task', async () => {
		const stored = () => Object.entries(localStorage).filter(([key]) => key.endsWith('-103')).map(([, text]) => text)
		let answer!: (value: unknown) => void
		sdk.tasksBulkCreate.mockImplementation(input => new Promise(resolve => answer = () => resolve(createAll(input))))
		const box = mountBox(103)

		await add(box, 'Buy milk')
		await box.get('textarea').setValue('Next one')
		await flushPromises()
		expect(stored()).toEqual(['Buy milk\nNext one'])

		answer(undefined)
		await flushPromises()
		expect(stored()).toEqual(['Next one'])
		await box.get('textarea').setValue('')
		expect(stored()).toEqual([])
	})

	it('fills the box after a reload with what was not sent', async () => {
		const box = mountBox(104)
		await box.get('textarea').setValue('One\nTwo')

		vi.resetModules()
		const {useUnsentTasks} = await import('@/composables/useUnsentTasks')
		const {setActivePinia} = await import('pinia')
		setActivePinia(createPinia())
		expect(useUnsentTasks(104).typed.value).toBe('One\nTwo')
	})
})
