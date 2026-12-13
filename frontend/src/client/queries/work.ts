// Fork (lsannicolas/vikunja): Slate work items (contract in the fork's docs/work.md). An item is a task of the owner's
// Work project; a claim is a lease whose work_item is the item, so the lease board query already carries the claims.
import {queryOptions, useMutation, useQuery} from '@tanstack/vue-query'
import {computed, type MaybeRefOrGetter, toValue} from 'vue'

import {client} from '@/client/generated/client.gen'
import {contextMutationOptions} from './contextMutation'
import {leaseBoardQuery, leaseKeys, refreshBoards} from './leases'
import {taskKeys} from './tasks'

// The Work project's identifier: its items are SL-1, SL-2, ...
export const WORK_IDENTIFIER = 'SL'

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
	prs: string[]
	notes_count: number
	created_at: string
	updated_at: string
}

export function workItemQuery(taskId: number) {
	return queryOptions({
		// Under the lease keys: every lease mutation refreshes the item too.
		queryKey: [...leaseKeys.all, 'work', taskId] as const,
		queryFn: async (): Promise<WorkItem> => (await client.get({url: `/work/${taskId}`})).data as WorkItem,
		enabled: taskId > 0,
		// Agents note, add PRs and finish while the task is open.
		refetchInterval: 30_000,
	})
}

// useClaimForTask finds the held claim on an item of the Work board.
export function useClaimForTask(taskId: MaybeRefOrGetter<number>, enabled: MaybeRefOrGetter<boolean>) {
	const {data: board} = useQuery(leaseBoardQuery(enabled))
	return computed(() => {
		if (!toValue(enabled)) return undefined
		const id = toValue(taskId)
		return board.value?.leases.find(l => l.work_item === id && (l.state === 'active' || l.state === 'review'))
	})
}

// The owner's Release: the item goes back to Ready and its lease ends.
export function useUnclaimWorkMutation() {
	return useMutation(contextMutationOptions({
		mutationFn: async ({taskId}: {taskId: number}) => {
			await client.post({url: `/work/${taskId}/unclaim`, body: {}, headers: {'Content-Type': 'application/json'}})
		},
		onSettled: ({taskId}, qc) => Promise.all([
			refreshBoards(qc),
			qc.invalidateQueries({queryKey: [...taskKeys.details, taskId]}),
		]),
	}))
}
