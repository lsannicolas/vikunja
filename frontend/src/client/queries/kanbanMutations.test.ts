import {beforeEach, describe, expect, it, vi} from 'vitest'
import {QueryClient, QueryObserver} from '@tanstack/vue-query'
import {orderedWorkBuckets, bucketHasMore, bucketKeys, kanbanKeys, kanbanQuery, type BoardData} from './kanban'
import {projectKeys} from './projects'
import {
	createBucketMutationOptions,
	deleteBucketMutationOptions,
	loadBucketPageMutationOptions,
	updateBucketMutationOptions,
} from './kanbanMutations'

const sdk = vi.hoisted(() => ({
	bucketsCreate: vi.fn(),
	bucketsDelete: vi.fn(),
	bucketsUpdate: vi.fn(),
	projectViewBucketsTasksList: vi.fn(),
	projectViewTasksList: vi.fn(),
}))
vi.mock('@/client/generated', () => sdk)
vi.mock('@/message', () => ({error: vi.fn(), success: vi.fn()}))
vi.mock('@/client/requestContext', () => ({
	captureClientRequestContext: () => 1,
	assertClientRequestContext: vi.fn(),
	isClientRequestContextCurrent: () => true,
	isRequestContextAbort: () => false,
}))

describe('board mutations', () => {
	beforeEach(() => vi.resetAllMocks())

	it('reads the next Ready page in claim order only on Work', async () => {
		for (const workBoard of [true, false]) {
			const client = new QueryClient()
			const params = {workBoard, filter: ''}
			client.setQueryData(kanbanKeys.board(1, 2, params), {pages: {3: 2}})
			sdk.projectViewBucketsTasksList.mockResolvedValue({data: {items: [
				{id: 3, title: 'Ready', count: 2, tasks: [{id: 5}]},
			]}})
			sdk.projectViewTasksList.mockResolvedValue({data: {items: [{id: 6}]}})
			await client.fetchQuery({...kanbanQuery(1, 2, params), staleTime: 0})
			expect(sdk.projectViewTasksList).toHaveBeenLastCalledWith(expect.objectContaining({
				query: expect.objectContaining(workBoard
					? {sort_by: ['priority', 'id'], order_by: ['desc', 'asc']}
					: {sort_by: ['position'], order_by: ['asc']}),
			}))
		}
	})

	it('orders local changes in Ready without changing the cache or Inbox', () => {
		const tasks = [{id: 5, priority: 0}, {id: 4, priority: 3}, {id: 2, priority: 3}]
		const buckets = [{title: 'Ready', tasks}, {title: 'Inbox', tasks}] as BoardData['buckets']
		expect(orderedWorkBuckets(buckets, {})[0].tasks.map(t => t.id)).toEqual([2, 4, 5])
		tasks[0].priority = 5
		expect(orderedWorkBuckets(buckets, {})[0].tasks.map(t => t.id)).toEqual([5, 2, 4])
		expect(orderedWorkBuckets(buckets, {})[1]).toBe(buckets[1])
		expect(tasks.map(t => t.id)).toEqual([5, 4, 2])
	})

	it('keeps a low priority drop off the first page until its page loads', () => {
		const tasks = Array.from({length: 26}, (_, id) => ({id, priority: id ? 1 : 0}))
		const buckets = [{id: 3, title: 'Ready', count: 40, tasks}] as BoardData['buckets']
		expect(orderedWorkBuckets(buckets, {3: 1})[0].tasks).toEqual(tasks.slice(1))
		expect(orderedWorkBuckets(buckets, {3: 2})[0].tasks.at(-1)?.id).toBe(0)
	})

	it('appends a bucket page and preserves other bucket metadata', async () => {
		const client = new QueryClient()
		const key = kanbanKeys.board(-1, 2)
		client.setQueryData(key, {
			buckets: [
				{id: 3, count: 2, tasks: [{id: 1}]},
				{id: 4, count: 0, tasks: []},
			],
			pages: {3: 1, 4: 1},
		})
		sdk.projectViewTasksList.mockResolvedValue({data: {items: [{id: 2}], total_pages: 2}})
		await client.getMutationCache()
			.build(client, loadBucketPageMutationOptions())
			.execute({project: -1, view: 2, params: {}, bucket: 3, page: 2})
		const board = client.getQueryData<BoardData>(key)!
		expect(board).toMatchObject({
			buckets: [{tasks: [{id: 1}, {id: 2}]}, {tasks: []}],
			pages: {3: 2, 4: 1},
		})
		expect(board.buckets.map(bucketHasMore)).toEqual([false, false])
	})

	it('keeps the pages scrolled into view when the board is read again', async () => {
		const client = new QueryClient()
		const key = kanbanKeys.board(1, 2)
		client.setQueryData(key, {
			buckets: [
				{id: 3, count: 3, tasks: [{id: 1}, {id: 2}, {id: 9}]},
				{id: 4, count: 5, tasks: [{id: 5}]},
			],
			pages: {3: 3, 4: 1},
		})
		sdk.projectViewBucketsTasksList.mockResolvedValue({data: {items: [
			{id: 3, count: 3, tasks: [{id: 7}]},
			{id: 4, count: 5, tasks: [{id: 5}]},
		]}})
		// Card 7 is new on top, so page 2 repeats a card of the page before it.
		sdk.projectViewTasksList.mockResolvedValueOnce({data: {items: [{id: 7}, {id: 1}]}})
		sdk.projectViewTasksList.mockResolvedValueOnce({data: {items: [{id: 2}]}})

		const board = await client.fetchQuery({...kanbanQuery(1, 2), staleTime: 0})

		expect(board.buckets.map(bucket => bucket.tasks.map(task => task.id))).toEqual([[7, 1, 2], [5]])
		expect(board.pages).toEqual({3: 3, 4: 1})
		expect(sdk.projectViewTasksList.mock.calls.map(([{query}]) => [query.page, query.filter])).toEqual([
			[2, 'bucket_id = 3'],
			[3, 'bucket_id = 3'],
		])
	})

	it('drops a page that a shorter bucket no longer has', async () => {
		const client = new QueryClient()
		client.setQueryData(kanbanKeys.board(1, 2), {
			buckets: [{id: 3, count: 2, tasks: [{id: 1}, {id: 2}]}],
			pages: {3: 2},
		})
		sdk.projectViewBucketsTasksList.mockResolvedValue({data: {items: [{id: 3, count: 1, tasks: [{id: 1}]}]}})

		const board = await client.fetchQuery({...kanbanQuery(1, 2), staleTime: 0})

		expect(board.pages).toEqual({3: 1})
		expect(sdk.projectViewTasksList).not.toHaveBeenCalled()
	})

	it('ignores a bucket page that arrives out of order', async () => {
		const client = new QueryClient()
		const key = kanbanKeys.board(-1, 2)
		const board = {buckets: [{id: 3, count: 5, tasks: [{id: 1}]}], pages: {3: 1}}
		client.setQueryData(key, board)
		sdk.projectViewTasksList.mockResolvedValue({data: {items: [{id: 7}], total_pages: 3}})
		await client.getMutationCache()
			.build(client, loadBucketPageMutationOptions())
			.execute({project: -1, view: 2, params: {}, bucket: 3, page: 3})
		expect(client.getQueryData<BoardData>(key)).toEqual(board)
	})

	it('invalidates the cached bucket list after adding a column', async () => {
		const client = new QueryClient()
		client.setQueryData(bucketKeys.list(1, 2), [{id: 3}])
		sdk.bucketsCreate.mockResolvedValue({data: {id: 5, title: 'new'}})
		await client.getMutationCache()
			.build(client, createBucketMutationOptions())
			.execute({project: 1, view: 2, bucket: {title: 'new'}})
		expect(client.getQueryState(bucketKeys.list(1, 2))?.isInvalidated).toBe(true)
	})

	it('refetches the project after a delete, because the backend clears its default and done bucket', async () => {
		const client = new QueryClient()
		client.setQueryData(kanbanKeys.board(1, 2), {buckets: [{id: 3, tasks: []}], pages: {3: 1}})
		const readProject = vi.fn().mockResolvedValue({id: 1})
		const unsubscribe = new QueryObserver(client, {
			queryKey: projectKeys.detail(1),
			queryFn: readProject,
		}).subscribe(() => {})
		await vi.waitFor(() => expect(readProject).toHaveBeenCalledTimes(1))
		sdk.bucketsDelete.mockResolvedValue({})
		await client.getMutationCache()
			.build(client, deleteBucketMutationOptions())
			.execute({project: 1, view: 2, bucket: 3})
		unsubscribe()
		expect(readProject).toHaveBeenCalledTimes(2)
	})

	it('sends limit and position along with a renamed bucket, because the PUT would reset them', async () => {
		const client = new QueryClient()
		client.setQueryData(kanbanKeys.board(1, 2), {
			buckets: [{id: 3, title: 'old', count: 1, tasks: [{id: 1}]}],
			pages: {3: 1},
		})
		sdk.bucketsUpdate.mockResolvedValue({data: {id: 3, title: 'new', count: 0, tasks: null}})
		await client.getMutationCache()
			.build(client, updateBucketMutationOptions())
			.execute({project: 1, view: 2, bucket: {id: 3, title: 'new', limit: 5, position: 100}})
		expect(sdk.bucketsUpdate).toHaveBeenCalledWith({
			path: {project: 1, view: 2, bucket: 3},
			body: {title: 'new', limit: 5, position: 100},
		})
	})
})
