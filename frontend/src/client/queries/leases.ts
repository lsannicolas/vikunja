// Fork (lsannicolas/vikunja): the agent lease board. The lease API is hand-written echo routes (contract in the
// fork's docs/leases.md), mounted on /api/v2 as well so this client can reach them; it has no generated SDK.
import {queryOptions, useMutation, useQuery} from '@tanstack/vue-query'
import {computed, type MaybeRefOrGetter, toValue} from 'vue'

import {client} from '@/client/generated/client.gen'
import {contextMutationOptions} from './contextMutation'
import {kanbanKeys} from './kanban'
import {taskKeys} from './tasks'

export const LEASE_BOARD_TITLE = 'Agent leases'

export type LeaseEvent = {
	kind: string
	note: string
	prs_done: number
	prs_total: number
	created_at: string
}

export type Lease = {
	id: number
	holder: string
	title: string
	repos: string[]
	paths: string[]
	branch?: string
	pr_url?: string
	sweep: string
	thread_id?: string
	thread_url: string
	state: 'active' | 'review' | 'released' | 'lapsed'
	expires_at: string
	ended_at?: string
	prs_done: number
	prs_total: number
	note: string
	task_id: number
	// A claim on a Work item (docs/work.md) holds the item's id here; its card is the item itself.
	work_item: number
	created_at: string
	events: LeaseEvent[]
}

export type LeaseWaiter = {
	id: number
	holder: string
	title: string
	repos: string[]
	paths: string[]
	thread_id?: string
	thread_url: string
	blocked_by_lease_id?: number
	blocked_by_session_id?: number
	wake_on?: 'merge' | 'review'
	task_id: number
	created_at: string
	state: 'waiting' | 'ready_to_wake'
	ready_at?: string
}

export type LeaseBoard = {
	leases: Lease[]
	waiters: LeaseWaiter[]
}

// Agents change these while they are open. The poll stops in a hidden tab, so coming back reads them at once.
export const AGENT_POLL = {
	refetchInterval: 30_000,
	refetchOnWindowFocus: 'always',
} as const

export const leaseKeys = {
	all: ['leases'] as const,
	board: () => [...leaseKeys.all, 'board'] as const,
}

async function getList<T>(url: string, state: string): Promise<T[]> {
	const {data} = await client.get({url, query: {state}})
	return (data ?? []) as T[]
}

export function leaseBoardQuery(enabled: MaybeRefOrGetter<boolean>) {
	return queryOptions({
		queryKey: leaseKeys.board(),
		queryFn: async (): Promise<LeaseBoard> => {
			const [active, done, waiters] = await Promise.all([
				getList<Lease>('/leases', 'active'),
				getList<Lease>('/leases', 'done'),
				// A waiter keeps its card until its agent is told, so the ready ones are read too.
				getList<LeaseWaiter>('/leases/waiters', 'open'),
			])
			return {leases: [...active, ...done], waiters}
		},
		enabled: () => toValue(enabled),
		// Agents move cards while the board is open.
		...AGENT_POLL,
	})
}

// useLeaseForTask finds the lease or parked request a card on the leases board stands for.
export function useLeaseForTask(taskId: MaybeRefOrGetter<number>, enabled: MaybeRefOrGetter<boolean>) {
	const {data: board} = useQuery(leaseBoardQuery(enabled))
	const item = computed(() => {
		const id = toValue(taskId)
		if (!board.value || !toValue(enabled)) return undefined
		return board.value.leases.find(l => l.task_id === id) ?? board.value.waiters.find(w => w.task_id === id)
	})
	return {item, board}
}

// taskId is a Work item whose page may be open: a release moves its card, which the page shows too.
export async function refreshBoards(qc: import('@tanstack/vue-query').QueryClient, taskId?: number) {
	await Promise.all([
		qc.invalidateQueries({queryKey: leaseKeys.all}),
		// The server moved the card; the lease board is small, so reloading it is cheap.
		qc.invalidateQueries({queryKey: kanbanKeys.all}),
		taskId && qc.invalidateQueries({queryKey: [...taskKeys.details, taskId]}),
	])
}

// Release and Extend report a failure where they were pressed (role="alert"), not in a toast.
export function useReleaseLeaseMutation() {
	return useMutation(contextMutationOptions({
		mutationFn: async ({id}: {id: number, taskId?: number}) => {
			await client.delete({url: `/leases/${id}`, query: {state: 'released'}})
		},
		onSettled: ({taskId}, qc) => refreshBoards(qc, taskId),
		toastError: () => false,
	}))
}

export function useExtendLeaseMutation() {
	return useMutation(contextMutationOptions({
		mutationFn: async ({id, ttlMinutes}: {id: number, ttlMinutes: number}) => {
			await client.post({url: `/leases/${id}/renew`, body: {ttl_minutes: ttlMinutes}, headers: {'Content-Type': 'application/json'}})
		},
		onSettled: (_input, qc) => refreshBoards(qc),
		toastError: () => false,
	}))
}
