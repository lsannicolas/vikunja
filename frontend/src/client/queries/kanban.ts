import {queryOptions, type QueryKey} from '@tanstack/vue-query'
import {bucketsList, projectViewBucketsTasksList, projectViewTasksList, type Bucket} from '@/client/generated'
import {normalizeTask, type TaskFilterParams, type TaskResponse} from './tasks'

export const TASKS_PER_BUCKET = 25
export const BUCKET_TASK_PARAMS = {
	per_page: TASKS_PER_BUCKET,
	expand: ['comment_count', 'is_unread'],
} satisfies TaskFilterParams

export type BucketResponse = Omit<Bucket,
	'id' |
	'title' |
	'count' |
	'limit' |
	'position' |
	'tasks'
> & {
	id: number
	title: string
	count: number
	limit: number
	position: number
	tasks: TaskResponse[]
}

export type BoardData = {buckets: BucketResponse[], pages: Record<number, number>}

export function normalizeBucket(bucket: Bucket): BucketResponse {
	if (typeof bucket.id !== 'number') {
		throw new Error('Bucket response is missing an id')
	}

	return {
		...bucket,
		id: bucket.id,
		title: bucket.title ?? '',
		count: bucket.count ?? 0,
		limit: bucket.limit ?? 0,
		position: bucket.position ?? 0,
		tasks: (bucket.tasks ?? []).map(normalizeTask),
	}
}

export function bucketHasMore(bucket: BucketResponse): boolean {
	return bucket.tasks.length < bucket.count
}

export const kanbanKeys = {
	all: ['kanban'] as const,
	view: (project: number, view: number) => [...kanbanKeys.all, project, view] as const,
	board: (project: number, view: number, params: TaskFilterParams = {}) =>
		[...kanbanKeys.view(project, view), params] as const,
	projectOf: (key: QueryKey): number | undefined => key[1] as number | undefined,
	viewOf: (key: QueryKey): number | undefined => key[2] as number | undefined,
	paramsOf: (key: QueryKey): TaskFilterParams | undefined => key[3] as TaskFilterParams | undefined,
}

// Own key root: everything under kanbanKeys holds BoardData.
export const bucketKeys = {
	all: ['buckets'] as const,
	list: (project: number, view: number) => [...bucketKeys.all, project, view] as const,
}

export function bucketsQuery(project: number, view: number) {
	return queryOptions({
		queryKey: bucketKeys.list(project, view),
		queryFn: async ({signal}): Promise<Bucket[]> =>
			(await bucketsList({path: {project, view}, signal})).data.items ?? [],
		enabled: project !== 0 && view !== 0,
	})
}

// Fork: local adds, moves and priority edits patch the cache between board reads.
export function orderedWorkBuckets(buckets: BucketResponse[], pages: BoardData['pages']) {
	return buckets.map(bucket => bucket.title === 'Ready'
		? {
			...bucket,
			tasks: [...bucket.tasks]
				.sort((a, b) => b.priority - a.priority || a.id - b.id)
				.slice(0, bucketHasMore(bucket) ? (pages[bucket.id] ?? 1) * TASKS_PER_BUCKET : undefined),
		}
		: bucket)
}

export type BoardParams = TaskFilterParams & {workBoard?: boolean}

export async function fetchBucketPage({project, view, params: {workBoard, ...params}, bucket, title, page, signal}: {
	project: number,
	view: number,
	params: BoardParams,
	bucket: number,
	title?: string,
	page: number,
	signal?: AbortSignal,
}): Promise<TaskResponse[]> {
	const ready = workBoard && title === 'Ready'
	const {data} = await projectViewTasksList({
		path: {project, view},
		query: {
			...params,
			...BUCKET_TASK_PARAMS,
			page,
			sort_by: ready ? ['priority', 'id'] : ['position'],
			order_by: ready ? ['desc', 'asc'] : ['asc'],
			filter: `${params.filter ? `(${params.filter}) && ` : ''}bucket_id = ${bucket}`,
		},
		signal,
	})
	return (data.items ?? []).map(normalizeTask)
}

export function appendTasks(tasks: TaskResponse[], more: TaskResponse[]): TaskResponse[] {
	const known = new Set(tasks.map(task => task.id))
	return [...tasks, ...more.filter(task => !known.has(task.id))]
}

export function kanbanQuery(project: number, view: number, params: BoardParams = {}) {
	return queryOptions({
		queryKey: kanbanKeys.board(project, view, params),
		queryFn: async ({client, queryKey, signal}): Promise<BoardData> => {
			const {workBoard: _workBoard, ...filters} = params
			const {data} = await projectViewBucketsTasksList({
				path: {project, view},
				query: {...filters, ...BUCKET_TASK_PARAMS},
				signal,
			})
			const buckets = (data.items ?? []).map(normalizeBucket)
			const pages: BoardData['pages'] = {}
			// The board answers with one page per bucket. A refetch reads the pages scrolled into view again too, or the
			// cards below the first page vanish. The cache is asked each time: a page can load during the refetch.
			const loadedPages = (bucket: number) => client.getQueryData<BoardData>(queryKey)?.pages[bucket] ?? 1
			await Promise.all(buckets.map(async bucket => {
				let page = 1
				while (page < loadedPages(bucket.id) && bucketHasMore(bucket)) {
					page++
					bucket.tasks = appendTasks(
						bucket.tasks,
						await fetchBucketPage({project, view, params, bucket: bucket.id, title: bucket.title, page, signal}),
					)
				}
				pages[bucket.id] = page
			}))
			return {buckets, pages}
		},
		enabled: project !== 0 && view !== 0,
	})
}
