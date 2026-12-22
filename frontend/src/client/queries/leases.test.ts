import {afterEach, expect, it, vi} from 'vitest'
import {focusManager, QueryClient, QueryObserver, type QueryObserverOptions} from '@tanstack/vue-query'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/client/generated/client.gen', () => ({client: {get}}))
vi.mock('@/message', () => ({error: vi.fn(), success: vi.fn()}))

import {leaseBoardQuery, type LeaseBoard} from './leases'

afterEach(() => focusManager.setFocused(undefined))

it('reads the leases at once when a hidden tab comes back, however fresh they are', async () => {
	get.mockImplementation(async ({url, query}) => ({data: url === '/leases/waiters' ? [{id: 1, state: query.state}] : []}))
	const client = new QueryClient({defaultOptions: {queries: {staleTime: 60_000, refetchOnWindowFocus: false}}})
	client.mount()
	const stop = new QueryObserver<LeaseBoard>(client, {...leaseBoardQuery(true), enabled: true} as QueryObserverOptions<LeaseBoard>)
		.subscribe(() => {})
	await vi.waitFor(() => expect(client.isFetching()).toBe(0))
	expect(get).toHaveBeenCalledTimes(3)

	focusManager.setFocused(false)
	focusManager.setFocused(true)

	await vi.waitFor(() => expect(get).toHaveBeenCalledTimes(6))
	stop()
	client.unmount()
})
