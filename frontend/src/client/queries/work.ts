// Fork (lsannicolas/vikunja): Slate work items (contract in the fork's docs/work.md). An item is a task of the owner's
// Work project; a claim is a lease whose work_item is the item, so the lease board query already carries the claims.
import {queryOptions, useMutation, useQuery} from '@tanstack/vue-query'
import {computed, type MaybeRefOrGetter, toValue} from 'vue'

import {tasksReadByIndex, type Task} from '@/client/generated'
import {client} from '@/client/generated/client.gen'
import {ApiError} from '@/client/problem'
import {holderWords} from '@/components/leases/leaseText'
import {useProjects} from '@/composables/useProjects'
import {PROJECT_VIEW_KINDS} from '@/constants/projectView'
import {contextMutationOptions} from './contextMutation'
import {bucketsQuery} from './kanban'
import type {ProjectResponse} from './projects'
import {
	AGENT_POLL,
	type Lease,
	type LeaseBoard,
	leaseBoardQuery,
	leaseKeys,
	refreshBoards,
	useReleaseLeaseMutation,
} from './leases'
import {useMoveTaskMutation} from './taskMutations'

// The Work project's identifier: its items are SL-1, SL-2, ...
export const WORK_IDENTIFIER = 'SL'

// An exact card number is a project index, not a task id or a word in its title.
export function useWorkReference(text: () => string) {
	return useQuery(computed(() => {
		const index = Number(/^SL-([1-9]\d*)$/i.exec(text().trim())?.[1] ?? 0)
		return queryOptions({
			queryKey: ['work-reference', index],
			enabled: index > 0 && Number.isSafeInteger(index),
			retry: false,
			staleTime: 0,
			queryFn: async ({signal}) => {
				const {data, response, error} = await tasksReadByIndex({
					path: {project: WORK_IDENTIFIER, index}, signal, throwOnError: false,
				})
				if (response?.status === 404) return null
				if (!data) throw error
				return data
			},
		})
	}))
}

export type WorkItem = {
	id: number
	ref: string
	title: string
	description: string
	repos: string[]
	bucket: 'inbox' | 'ready' | 'doing' | 'review' | 'done' | ''
	priority: number
	due?: string
	labels: string[]
	url: string
	claim?: {
		holder: string
		thread_url: string
		lease_id: number
		expires_at: string
		created_at: string
	}
	// The item's last claim when it lapsed and the owner has not cleared it (docs/work.md).
	lapsed?: WorkLapse
	prs: string[]
	notes_count: number
	created_at: string
	updated_at: string
}

export type WorkLapse = {
	holder: string
	thread_url: string
	lease_id: number
	lapsed_at: string
	prs_done: number
	prs_total: number
}

// A claim keeps its card in these columns; moving it anywhere else releases the claim first.
export const CLAIM_COLUMNS = ['Doing', 'Review']

// What each empty column of the Work board says arrives there, and from where.
export const WORK_EMPTY: Record<string, string> = {
	Inbox: 'No drafts. Items you add or agents file land here.',
	Ready: 'Nothing ready for agents. Move an item here from Inbox.',
	Doing: 'Nothing claimed. An agent\'s claim moves an item here from Ready.',
	Review: 'Items wait here while their pull requests are open.',
	Done: 'Finished items land here.',
}

// Quick add only where the owner drafts or queues work.
export const WORK_ADD_COLUMNS = ['Inbox', 'Ready']

export function workItemQuery(taskId: number) {
	return queryOptions({
		// Under the lease keys: every lease mutation refreshes the item too.
		queryKey: [...leaseKeys.all, 'work', taskId] as const,
		queryFn: async (): Promise<WorkItem> => (await client.get({url: `/work/${taskId}`})).data as WorkItem,
		enabled: taskId > 0,
		// Agents note, add PRs and finish while the task is open.
		...AGENT_POLL,
	})
}

export function heldClaim(board: LeaseBoard | undefined, taskId: number): Lease | undefined {
	return board?.leases.find(l => l.work_item === taskId && (l.state === 'active' || l.state === 'review'))
}

// The item's last claim, as a lapse, when it lapsed and was not cleared: the same rule as the item's `lapsed`. A claim
// lapses at its expires_at, however late the server noticed.
// shortcut: the board holds the newest 100 ended leases, so an older lapse shows on the item's page only.
export function lastLapse(board: LeaseBoard | undefined, taskId: number): WorkLapse | undefined {
	const last = board?.leases.filter(l => l.work_item === taskId).reduce<Lease | undefined>((a, l) => !a || l.id > a.id ? l : a, undefined)
	if (!last || last.state !== 'lapsed' || last.events.some(e => e.kind === 'cleared')) return undefined
	return {holder: last.holder, thread_url: last.thread_url, lease_id: last.id, lapsed_at: last.expires_at,
		prs_done: last.prs_done, prs_total: last.prs_total}
}

// useWorkClaim finds the held claim on an item of the Work board, or its uncleared lapse.
export function useWorkClaim(taskId: MaybeRefOrGetter<number>, enabled: MaybeRefOrGetter<boolean>) {
	const {data: board} = useQuery(leaseBoardQuery(enabled))
	const claim = computed(() => toValue(enabled) ? heldClaim(board.value, toValue(taskId)) : undefined)
	const lapse = computed(() => toValue(enabled) && !claim.value ? lastLapse(board.value, toValue(taskId)) : undefined)
	return {claim, lapse, board}
}

// The Work project's kanban view: its one manual kanban.
export function workKanbanView(project: ProjectResponse | undefined) {
	return project?.views.find(v => v.view_kind === PROJECT_VIEW_KINDS.KANBAN && v.bucket_configuration_mode === 'manual')
}

// The Work project's kanban view and its columns.
export function useWorkColumns(projectId: MaybeRefOrGetter<number>) {
	const projectList = useProjects()
	const view = computed(() => workKanbanView(projectList.projects[toValue(projectId)]))
	const {data: buckets} = useQuery(computed(() => bucketsQuery(toValue(projectId), view.value?.id ?? 0)))
	const columns = computed(() => (buckets.value ?? []).flatMap(b => b.id ? [{id: b.id, title: b.title ?? ''}] : []))
	return {view, buckets: columns}
}

// Why a move was refused, from its error: the server's own words, or the claim that holds the card (docs/work.md).
export function moveFailure(ref: string, to: string, e: unknown, released: boolean): string {
	const details = e instanceof ApiError ? e.details as {reason?: string, holder?: string} | undefined : undefined
	if (details?.reason === 'claimed') {
		return `${ref} is claimed by ${details.holder ? holderWords(details.holder) : 'an agent'}, so it did not move. Release the claim to move it.`
	}
	const detail = e instanceof Error ? e.message : String(e)
	return released
		? `${ref} was released and is back in Ready, but moving it to ${to} did not go through: ${detail}`
		: `Moving ${ref} to ${to} did not go through: ${detail}`
}

// The owner's Move to: a claimed item leaves Doing and Review only once its claim is released (the server refuses
// the move otherwise), so the release goes first. It resolves to '' once the item has moved, or to what is now true,
// which the caller shows where the move was made.
export function useWorkMove() {
	const release = useReleaseLeaseMutation()
	const move = useMoveTaskMutation()
	return async ({project, view, task, ref, bucket, claim}: {
		project: number,
		view: number,
		task: Task,
		ref: string,
		bucket: {id: number, title: string},
		claim?: Lease,
	}): Promise<string> => {
		const releaseFirst = claim !== undefined && !CLAIM_COLUMNS.includes(bucket.title)
		if (releaseFirst) {
			try {
				await release.mutateAsync({id: claim.id, taskId: claim.work_item})
			} catch (e) {
				return `Release did not go through: ${e instanceof Error ? e.message : String(e)}. ${ref} has not moved.`
			}
		}
		try {
			await move.mutateAsync({project, view, bucket: bucket.id, task, quiet: true})
			return ''
		} catch (e) {
			return moveFailure(ref, bucket.title, e, releaseFirst)
		}
	}
}

// The owner clears a lapse once its open work is dealt with; agents cannot.
export function useClearLapseMutation() {
	return useMutation(contextMutationOptions({
		mutationFn: async ({taskId}: {taskId: number}) => {
			await client.post({url: `/work/${taskId}/clear-lapse`, body: {}, headers: {'Content-Type': 'application/json'}})
		},
		onSettled: ({taskId}, qc) => refreshBoards(qc, taskId),
		toastError: () => false,
	}))
}
