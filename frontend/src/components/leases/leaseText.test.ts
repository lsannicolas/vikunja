import {describe, expect, it} from 'vitest'

import type {Lease} from '@/client/queries/leases'
import {claimTime, clock, holderParts, holderWords, lapseText, releaseQuestion} from './leaseText'

const MIN = 60_000
const T0 = Date.parse('2026-12-13T12:00:00Z')
const at = (minutes: number) => new Date(T0 + minutes * MIN)
const iso = (minutes: number) => at(minutes).toISOString()

// A claim taken at T0 for ttl minutes, renewed at the given minutes after T0 (each renew sets a new end).
function claim(ttl: number, renewals: {at: number, ttl: number}[] = []): Lease {
	const last = renewals.at(-1)
	return {
		id: 7, holder: 'T3 · Fleet block sweep', title: 'SL-12: Fleet block', repos: [], sweep: '', thread_url: '',
		state: 'active', expires_at: iso(last ? last.at + last.ttl : ttl), prs_done: 2, prs_total: 3, note: '',
		task_id: 0, work_item: 12, created_at: iso(0),
		events: [
			{kind: 'acquired', note: '', prs_done: 0, prs_total: 0, created_at: iso(0)},
			...renewals.map(r => ({kind: 'renewed', note: '', prs_done: 0, prs_total: 0, created_at: iso(r.at)})),
		],
	}
}

describe('the claim line', () => {
	it('is fresh and says when the next renew is due', () => {
		const t = claimTime(claim(240), at(20))
		expect(t).toEqual({late: false, words: 'renews', at: iso(60)})
	})

	it('counts from the last renew', () => {
		const t = claimTime(claim(240, [{at: 50, ttl: 240}]), at(70))
		expect(t).toEqual({late: false, words: 'renews', at: iso(110)})
	})

	it('says when it ends once the renew is overdue, before the last window', () => {
		const t = claimTime(claim(240), at(90))
		expect(t).toEqual({late: false, words: 'ends', at: iso(240)})
	})

	it('is late in its last hour', () => {
		expect(claimTime(claim(240), at(179)).late).toBe(false)
		const t = claimTime(claim(240), at(180))
		expect(t).toEqual({late: true, words: 'renewal late, ends', at: iso(240)})
	})

	it('is late in the last quarter of a short term, and never promises a renew after its end', () => {
		expect(claimTime(claim(30), at(10))).toEqual({late: false, words: 'ends', at: iso(30)})
		expect(claimTime(claim(30), at(23)).late).toBe(true)
	})
})

describe('a lapsed claim', () => {
	it('names when it lapsed, the machine and the PRs still open', () => {
		const lapse = {holder: 'T3 · Board polish', lapsed_at: iso(122), prs_done: 1, prs_total: 3}
		expect(lapseText(lapse, at(130))).toBe(`Claim lapsed ${clock(iso(122))}, T3, 2 PRs open`)
	})

	it('leaves out the PRs when none are open and says the day when it was not today', () => {
		const lapse = {holder: 'Mac · Claude Code', lapsed_at: iso(0), prs_done: 1, prs_total: 1}
		const text = lapseText(lapse, at(3 * 24 * 60))
		expect(text).toMatch(/^Claim lapsed \S+ \S+ \d\d:\d\d, Mac$/)
	})
})

describe('the holder', () => {
	it('splits the machine from the thread at its dot', () => {
		expect(holderParts('T3 · Fleet block sweep')).toEqual({machine: 'T3', mark: 'T3', name: 'Fleet block sweep'})
		expect(holderParts('Mac · Claude Code')).toEqual({machine: 'Mac', mark: 'M', name: 'Claude Code'})
	})

	it('keeps a holder without a dot whole', () => {
		expect(holderParts('T3 thread')).toEqual({machine: 'T3', mark: 'T3', name: 'T3 thread'})
	})

	it('joins further parts with commas, never the dot', () => {
		expect(holderParts('T3 · Fleet · sweep 2')).toEqual({machine: 'T3', mark: 'T3', name: 'Fleet, sweep 2'})
	})

	it('reads as words in a sentence, the way the server says it', () => {
		expect(holderWords('T3 · Fleet block sweep')).toBe('T3 (Fleet block sweep)')
		expect(holderWords('T3 · Fleet · sweep 2')).toBe('T3 (Fleet, sweep 2)')
		expect(holderWords('T3 thread')).toBe('T3 thread')
	})
})

describe("Release's question", () => {
	it('asks to send the item back to Ready, or to release and move it', () => {
		expect(releaseQuestion('SL-12')).toBe('Release SL-12 to Ready?')
		expect(releaseQuestion('SL-12', 'Ready')).toBe('Release SL-12 to Ready?')
		expect(releaseQuestion('SL-12', 'Done')).toBe('Release SL-12 and move it to Done?')
	})
})
