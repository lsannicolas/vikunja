import {
	keepPreviousData,
	queryOptions,
	useMutation,
	useQuery,
} from '@tanstack/vue-query'
import {
	sessionsList,
	sessionsDelete,
	type Session,
} from '@/client/generated'
import {
	removeFromPages,
	toPaginated,
	type Paginated,
} from './pagination'
import {computed, type Ref} from 'vue'
import {client} from '@/client/generated/client.gen'
import {AGENT_POLL, leaseKeys} from './leases'
import {contextMutationOptions} from './contextMutation'
import {i18n} from '@/i18n'

export type SessionPage = Paginated<Session>

export const sessionKeys = {
	all: ['sessions'] as const,
	list: (page: number) => ['sessions', 'list', page] as const,
}

export function sessionsQuery(page: number) {
	return queryOptions({
		queryKey: sessionKeys.list(page),
		queryFn: async ({signal}): Promise<SessionPage> => {
			const {data} = await sessionsList({
				query: {page},
				signal,
			})
			return toPaginated(data, page)
		},
		placeholderData: keepPreviousData,
		staleTime: 0,
	})
}

export function deleteSessionMutationOptions() {
	return contextMutationOptions({
		mutationFn: async (id: string) => {
			await sessionsDelete({path: {session: id}})
		},
		onSuccess: (_data, id, client) => removeFromPages<Session>(client, sessionKeys.all, session => session.id === id),
		onSettled: (_id, client) => client.invalidateQueries({queryKey: sessionKeys.all}),
		successMessage: () => i18n.global.t('user.settings.sessions.deleteSuccess'),
	})
}

export function useDeleteSessionMutation() {
	return useMutation(deleteSessionMutationOptions())
}

// Fork: like leases, the session routes in docs/sessions.md have no generated SDK.
export type AgentSession = {
	id: number
	holder: string
	title: string
	repo: string
	branch: string
	pr_url?: string
	paths: string[]
	thread_url: string
	state: 'active' | 'ended' | 'lapsed'
	last_heartbeat_at: string
	expires_at: string
	ended_at?: string
	handoffs: {id: number, status: string, from_holder: string, title: string, ask: string}[]
}

const agentSessionKey = ['agent-sessions'] as const

export function useAgentSessions(ended: Ref<boolean>) {
	const state = computed(() => ended.value ? 'done' : 'active')
	return useQuery({
		queryKey: [...agentSessionKey, state],
		queryFn: async ({queryKey}) => {
			const {data} = await client.get({url: '/sessions', query: {state: queryKey[1]}})
			return (data ?? []) as AgentSession[]
		},
		...AGENT_POLL,
	})
}

export function useEndSessionMutation() {
	return useMutation(contextMutationOptions({
		mutationFn: async ({id, force}: {id: number, force: boolean}) => {
			await client.delete({url: `/sessions/${id}`, query: force ? {force: true} : {}})
		},
		onSettled: (_input, qc) => Promise.all([
			qc.invalidateQueries({queryKey: agentSessionKey}),
			qc.invalidateQueries({queryKey: leaseKeys.all}),
		]),
		successMessage: () => 'Session ended.',
		toastError: () => false,
	}))
}
