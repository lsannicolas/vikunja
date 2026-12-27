import {beforeEach, describe, expect, it, vi} from 'vitest'
import {flushPromises, mount} from '@vue/test-utils'
import {createPinia, setActivePinia} from 'pinia'
import {QueryClient, VueQueryPlugin} from '@tanstack/vue-query'

const api = vi.hoisted(() => ({
	item: {} as Record<string, unknown>,
	leases: [] as Record<string, unknown>[],
	calls: [] as string[],
	// what a POST waits for, so a test can hold Extend busy
	gate: Promise.resolve() as Promise<unknown>,
}))

// The lease and work routes have no generated SDK: the panel reaches them through the bare client.
vi.mock('@/client/generated/client.gen', () => ({
	client: {
		get: vi.fn(async ({url, query}: {url: string, query?: {state?: string}}) => {
			if (url.startsWith('/work/')) return {data: api.item}
			if (url === '/leases') return {data: query?.state === 'active' ? api.leases : []}
			if (url === '/leases/waiters') return {data: []}
			throw new Error(`unexpected GET ${url}`)
		}),
		post: vi.fn(async ({url}: {url: string}) => {
			api.calls.push(`POST ${url}`)
			await api.gate
			return {data: {}}
		}),
		// The server's release sends the item back to Ready.
		delete: vi.fn(async ({url}: {url: string}) => {
			api.calls.push(`DELETE ${url}`)
			api.leases = []
			api.item = {...api.item, bucket: 'ready', claim: undefined}
			return {data: {}}
		}),
	},
}))

vi.mock('@/client/generated', () => ({
	bucketsList: vi.fn(async () => ({data: {items: [
		{id: 1, title: 'Inbox'}, {id: 2, title: 'Ready'}, {id: 3, title: 'Doing'}, {id: 4, title: 'Review'}, {id: 5, title: 'Done'},
	]}})),
	taskBucketUpdate: vi.fn(async ({path}: {path: {bucket: number}}) => {
		api.calls.push(`MOVE to ${path.bucket}`)
		return {data: {bucket_id: path.bucket, task_id: 12}}
	}),
}))

vi.mock('@/composables/useProjects', () => ({
	useProjects: () => ({projects: {2: {id: 2, views: [{id: 12, view_kind: 'kanban', bucket_configuration_mode: 'manual'}]}}}),
}))

vi.mock('@/message', () => ({error: vi.fn(), success: vi.fn()}))

import WorkClaimPanel from './WorkClaimPanel.vue'

const now = Date.now()
const CLAIM = {
	id: 7, holder: 'T3 · Fleet block sweep', title: 'SL-12: Fleet block', repos: ['vikunja'], sweep: '',
	thread_url: 'https://t3.example/thread/1', state: 'active', expires_at: new Date(now + 3 * 3600_000).toISOString(),
	prs_done: 1, prs_total: 2, note: '', task_id: 0, work_item: 12, created_at: new Date(now - 600_000).toISOString(),
	events: [],
}

function item(bucket: string, claimed: boolean) {
	return {
		id: 12, ref: 'SL-12', title: 'Fleet block', description: '', repos: ['vikunja'], bucket, priority: 0, labels: [],
		url: '', prs: ['https://github.com/lsannicolas/vikunja/pull/3'], notes_count: 0, created_at: '', updated_at: '',
		...(claimed ? {claim: {holder: CLAIM.holder, thread_url: CLAIM.thread_url, lease_id: 7, expires_at: CLAIM.expires_at, created_at: CLAIM.created_at}} : {}),
	}
}

async function mountPanel() {
	setActivePinia(createPinia())
	const wrapper = mount(WorkClaimPanel, {
		props: {task: {id: 12, project_id: 2, title: 'Fleet block'}},
		attachTo: document.body,
		global: {
			plugins: [[VueQueryPlugin, {queryClient: new QueryClient({defaultOptions: {queries: {retry: false}}})}]],
			stubs: {Icon: true},
		},
	})
	await flushPromises()
	return wrapper
}

const button = (w: Awaited<ReturnType<typeof mountPanel>>, name: string) =>
	w.findAll('button').find(b => b.text() === name)

beforeEach(() => {
	api.calls = []
	api.gate = Promise.resolve()
})

it('offers a jump to the existing comments only when there are comments', async () => {
	api.item = {...item('doing', true), notes_count: 2}
	api.leases = [CLAIM]
	const w = await mountPanel()
	await button(w, 'Comments (2)')!.trigger('click')
	expect(w.emitted('comments')).toHaveLength(1)
	expect(api.calls).toEqual([])
	w.unmount()
	api.item = item('doing', true)
	const empty = await mountPanel()
	expect(empty.text()).not.toContain('Comments')
	empty.unmount()
})

describe("Release's confirm", () => {
	beforeEach(() => {
		api.item = item('doing', true)
		api.leases = [CLAIM]
	})

	it('asks in place before it releases, with Keep focused', async () => {
		const w = await mountPanel()
		expect(w.text()).toContain('Fleet block sweep')
		await button(w, 'Release')!.trigger('click')

		expect(w.text()).toContain('Release SL-12 to Ready?')
		expect(document.activeElement?.textContent?.trim()).toBe('Keep')
		expect(api.calls).toEqual([])
		w.unmount()
	})

	it('keeps the claim on Keep and on Esc', async () => {
		const w = await mountPanel()
		await button(w, 'Release')!.trigger('click')
		await button(w, 'Keep')!.trigger('click')
		expect(w.text()).not.toContain('Release SL-12 to Ready?')

		await button(w, 'Release')!.trigger('click')
		await w.find('.release-ask').trigger('keydown', {key: 'Escape'})
		expect(w.text()).not.toContain('Release SL-12 to Ready?')
		expect(api.calls).toEqual([])
		w.unmount()
	})

	it('releases exactly the claim on screen once confirmed', async () => {
		const w = await mountPanel()
		await button(w, 'Release')!.trigger('click')
		await w.findAll('.release-ask button').find(b => b.text() === 'Release')!.trigger('click')
		await flushPromises()
		expect(api.calls).toEqual(['DELETE /leases/7'])
		w.unmount()
	})

	it('says where the item went once released, with focus on the panel', async () => {
		const w = await mountPanel()
		await button(w, 'Release')!.trigger('click')
		await w.findAll('.release-ask button').find(b => b.text() === 'Release')!.trigger('click')
		await flushPromises()
		expect(w.find('[role="status"]').text()).toBe('Released. SL-12 is back in Ready.')
		expect(document.activeElement).toBe(w.find('.work-claim').element)
		w.unmount()
	})

	it('asks for the page\'s other ways out of Doing, then releases and moves', async () => {
		const w = await mountPanel()
		const panel = w.vm as unknown as {releaseFirst: (to: string) => boolean}
		expect(panel.releaseFirst('Review')).toBe(false)
		expect(panel.releaseFirst('Done')).toBe(true)
		await flushPromises()
		expect(w.text()).toContain('Release SL-12 and move it to Done?')
		expect(api.calls).toEqual([])

		await w.findAll('.release-ask button').find(b => b.text() === 'Release')!.trigger('click')
		await flushPromises()
		expect(api.calls).toEqual(['DELETE /leases/7', 'MOVE to 5'])
		expect(w.find('[role="status"]').text()).toBe('Released. SL-12 is in Done.')
		w.unmount()
	})

	it('gives focus back to what asked on Keep', async () => {
		const done = document.body.appendChild(document.createElement('button'))
		const w = await mountPanel()
		done.focus()
		;(w.vm as unknown as {releaseFirst: (to: string) => boolean}).releaseFirst('Done')
		await flushPromises()
		expect(document.activeElement?.textContent?.trim()).toBe('Keep')
		await button(w, 'Keep')!.trigger('click')
		await flushPromises()
		expect(document.activeElement).toBe(done)
		w.unmount()
		done.remove()
	})

	it('lets an unclaimed item go to Done itself', async () => {
		api.item = item('ready', false)
		api.leases = []
		const w = await mountPanel()
		expect((w.vm as unknown as {releaseFirst: (to: string) => boolean}).releaseFirst('Done')).toBe(false)
		w.unmount()
	})
})

describe('a busy Extend', () => {
	it('keeps the focus and says it is busy, and the other buttons wait', async () => {
		api.item = item('doing', true)
		api.leases = [CLAIM]
		let open = () => {}
		api.gate = new Promise<void>(resolve => { open = resolve })
		const w = await mountPanel()
		const extend = button(w, 'Extend 1 h')!
		;(extend.element as HTMLButtonElement).focus()
		await extend.trigger('click')

		expect(extend.text()).toBe('Extending…')
		expect((extend.element as HTMLButtonElement).disabled).toBe(false)
		expect(extend.attributes('aria-disabled')).toBe('true')
		expect(extend.attributes('aria-busy')).toBe('true')
		expect(document.activeElement).toBe(extend.element)
		expect((button(w, 'Release')!.element as HTMLButtonElement).disabled).toBe(true)

		await extend.trigger('click')
		expect(api.calls).toEqual(['POST /leases/7/renew'])

		open()
		await flushPromises()
		expect(extend.text()).toBe('Extend 1 h')
		expect(document.activeElement).toBe(extend.element)
		w.unmount()
	})
})

describe('Move to', () => {
	it('lists the five columns and moves an unclaimed item at once', async () => {
		api.item = item('ready', false)
		api.leases = []
		const w = await mountPanel()
		await button(w, 'Move to…')!.trigger('click')

		const columns = w.findAll('.work-move__list button')
		expect(columns.map(b => b.text())).toEqual(['Inbox', 'Ready', 'Doing', 'Review', 'Done'])
		expect(columns[1].attributes('aria-current')).toBe('true')

		await columns[0].trigger('click')
		await flushPromises()
		expect(api.calls).toEqual(['MOVE to 1'])
		w.unmount()
	})

	it('asks Release first for a claimed item leaving Doing, then releases and moves', async () => {
		api.item = item('doing', true)
		api.leases = [CLAIM]
		const w = await mountPanel()
		await button(w, 'Move to…')!.trigger('click')
		await w.findAll('.work-move__list button').find(b => b.text() === 'Done')!.trigger('click')

		expect(w.text()).toContain('Release SL-12 and move it to Done?')
		expect(api.calls).toEqual([])

		await w.findAll('.release-ask button').find(b => b.text() === 'Release')!.trigger('click')
		await flushPromises()
		expect(api.calls).toEqual(['DELETE /leases/7', 'MOVE to 5'])
		expect(w.find('[role="status"]').text()).toBe('Released. SL-12 is in Done.')
		expect(document.activeElement).toBe(w.find('.work-claim').element)
		w.unmount()
	})

	it('gives focus back to the column that asked on Keep', async () => {
		api.item = item('doing', true)
		api.leases = [CLAIM]
		const w = await mountPanel()
		await button(w, 'Move to…')!.trigger('click')
		await w.findAll('.work-move__list button').find(b => b.text() === 'Done')!.trigger('click')
		await button(w, 'Keep')!.trigger('click')
		await flushPromises()
		expect(document.activeElement?.textContent?.trim()).toBe('Done')
		expect(api.calls).toEqual([])
		w.unmount()
	})

	it('moves a claimed item between Doing and Review without asking', async () => {
		api.item = item('doing', true)
		api.leases = [CLAIM]
		const w = await mountPanel()
		await button(w, 'Move to…')!.trigger('click')
		await w.findAll('.work-move__list button').find(b => b.text() === 'Review')!.trigger('click')
		await flushPromises()
		expect(api.calls).toEqual(['MOVE to 4'])
		w.unmount()
	})
})
