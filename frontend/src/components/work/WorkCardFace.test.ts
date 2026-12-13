import {describe, expect, it, vi} from 'vitest'
import {mount} from '@vue/test-utils'
import {createPinia, setActivePinia} from 'pinia'
import {QueryClient, VueQueryPlugin} from '@tanstack/vue-query'

import type {Lease} from '@/client/queries/leases'
import type {TaskResponse} from '@/client/queries/tasks'
import type {WorkLapse} from '@/client/queries/work'

vi.mock('@/message', () => ({error: vi.fn(), success: vi.fn()}))

import WorkCardFace from './WorkCardFace.vue'

const at = (minutes: number) => new Date(Date.now() + minutes * 60_000).toISOString()

// A claim taken `age` minutes ago for `ttl` minutes, never renewed.
function claim(age: number, ttl: number): Lease {
	return {
		id: 7, holder: 'T3 · Fleet block sweep', title: 'SL-12: Fleet block', repos: ['vikunja'], sweep: '',
		thread_url: '', state: 'active', expires_at: at(ttl - age), prs_done: 1, prs_total: 2, note: '',
		task_id: 0, work_item: 12, created_at: at(-age), events: [],
	} as unknown as Lease
}

const LAPSE: WorkLapse = {holder: 'T3 · Board polish', thread_url: '', lease_id: 8, lapsed_at: at(-5), prs_done: 0, prs_total: 2}

function face({claim, lapse, done = false}: {claim?: Lease, lapse?: WorkLapse, done?: boolean}) {
	setActivePinia(createPinia())
	const task = {id: 12, project_id: 2, title: 'Fleet block', identifier: 'SL-12', index: 12, labels: [], priority: 0, done}
	return mount(WorkCardFace, {
		props: {task: task as unknown as TaskResponse, claim, lapse},
		global: {
			plugins: [[VueQueryPlugin, {queryClient: new QueryClient()}]],
			stubs: {Icon: true, PriorityLabel: true, RouterLink: {template: '<a><slot /></a>'}},
		},
	})
}

describe('the claim line on a Work card', () => {
	it('says when a fresh claim renews, without colour', () => {
		const w = face({claim: claim(10, 240)})
		const when = w.find('.lease-face__when')
		expect(when.text()).toMatch(/^renews\s\d{2}:\d{2}$/)
		expect(when.classes()).not.toContain('is-late')
		expect(w.find('.lease-face__who').text()).toContain('Fleet block sweep')
	})

	it('turns warn, with words, in its last renewal window', () => {
		const when = face({claim: claim(50, 60)}).find('.lease-face__when')
		expect(when.classes()).toContain('is-late')
		expect(when.text()).toMatch(/^renewal late, ends\s\d{2}:\d{2}$/)
	})

	it('keeps a lapse on the card, with who held it and the open PRs', () => {
		const w = face({lapse: LAPSE})
		const note = w.find('.lease-face__note')
		expect(note.classes()).toContain('is-late')
		expect(note.text()).toMatch(/^Claim lapsed (\d{1,2} \w{3} )?\d{2}:\d{2}, T3, 2 PRs open$/)
		expect(w.find('.lease-face__when').exists()).toBe(false)
	})

	it('shows no lapse on finished work', () => {
		expect(face({lapse: LAPSE, done: true}).find('.lease-face__note').exists()).toBe(false)
	})
})
