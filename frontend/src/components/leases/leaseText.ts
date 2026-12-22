// Fork (lsannicolas/vikunja): words and numbers the lease card and sheet share.
import {nextTick} from 'vue'

import type {Lease, LeaseBoard, LeaseWaiter} from '@/client/queries/leases'

export function isWaiter(x: Lease | LeaseWaiter): x is LeaseWaiter {
	return x.state === 'waiting' || x.state === 'ready_to_wake'
}

// "T3 thread" -> "T3", "Mac · Claude Code" -> "M"
export function holderMark(holder: string): string {
	const first = holder.trim().split(/\s+/)[0] ?? ''
	return first.length <= 2 ? first.toUpperCase() : first.charAt(0).toUpperCase()
}

// A holder names its machine, then its thread: "T3 · Fleet block sweep" is machine T3 (mark T3), thread "Fleet block
// sweep"; "Mac · Claude Code" is Mac (mark M). A holder without the dot is its own thread name. Nothing on screen
// keeps the dot: further parts join the name with commas.
export function holderParts(holder: string): {machine: string, mark: string, name: string} {
	const [machine = '', ...rest] = holder.split('·').map(s => s.trim())
	if (!rest.length) return {machine: holder.trim().split(/\s+/)[0] ?? '', mark: holderMark(holder), name: holder.trim()}
	return {machine, mark: holderMark(machine), name: rest.join(', ')}
}

// A holder in a sentence: "T3 (Fleet block sweep)", or a holder without the dot as it is. The server words its
// refusals the same way.
export function holderWords(holder: string): string {
	const {machine, name} = holderParts(holder)
	return holder.includes('·') ? `${machine} (${name})` : name
}

// Focus goes back to a card after a sheet or a question closes. A card that moved to another column is drawn anew
// there, so it is found by its task id once the board has drawn it: TanStack Query tells the view about new data on a
// zero timeout, and the view draws on the next tick. A folded column hides its cards, so a card that went into one
// gives the focus to the card that was beside it, read before it moved, or else to the page's main area.
export async function focusCard(taskId: number, beside = cardBeside(taskId)) {
	await new Promise(resolve => setTimeout(resolve))
	await nextTick()
	const card = (id?: number) => id ? document.querySelector<HTMLElement>(`.task-item[data-task-id="${id}"] :is(a[href], button)`) : null
	for (const target of [card(taskId), card(beside), document.getElementById('main-content')]) {
		target?.focus()
		if (target && document.activeElement === target) return
	}
}

// The card next to a card in its column, or the one before it.
export function cardBeside(taskId: number): number | undefined {
	const item = document.querySelector(`.task-item[data-task-id="${taskId}"]`)
	const near = [item?.nextElementSibling, item?.previousElementSibling].find(e => e?.matches('.task-item[data-task-id]'))
	return Number((near as HTMLElement | undefined)?.dataset.taskId) || undefined
}

export function clock(iso: string | undefined): string {
	if (!iso) return ''
	return new Date(iso).toLocaleTimeString([], {hour: '2-digit', minute: '2-digit', hourCycle: 'h23'})
}

// "14:02" today, "12 Dec 14:02" on another day.
export function when(iso: string, now: Date): string {
	const d = new Date(iso)
	if (d.toDateString() === now.toDateString()) return clock(iso)
	return `${d.toLocaleDateString([], {day: 'numeric', month: 'short'})} ${clock(iso)}`
}

export function duration(fromIso: string, to: Date): string {
	const minutes = Math.max(0, Math.round((to.getTime() - new Date(fromIso).getTime()) / 60_000))
	if (minutes < 60) return `${minutes} min`
	const h = Math.floor(minutes / 60)
	const m = minutes % 60
	return m ? `${h} h ${m} min` : `${h} h`
}

// How long ago the lease was last renewed ('' when it never was).
export function renewedAgo(l: Lease, now: Date): string {
	const r = l.events.filter(e => e.kind === 'renewed').at(-1)
	return r ? duration(r.created_at, now) : ''
}

const MAX_TTL_MINUTES = 480

// The ttl_minutes that moves a lease's end 1 h later, within the 8 h a renew may reach.
export function oneHourMore(l: Lease): number {
	const left = Math.max(0, Math.round((new Date(l.expires_at).getTime() - Date.now()) / 60_000))
	return Math.min(MAX_TTL_MINUTES, left + 60)
}

export function prsText(l: Lease): string {
	if (l.prs_total > 0) return `${l.prs_done} of ${l.prs_total} PRs merged`
	return l.prs_done > 0 ? `${l.prs_done} PRs merged` : ''
}

// "home-microservices#861" for a GitHub pull request, else the whole URL.
export function prName(url: string): string {
	const m = url.match(/github\.com\/[^/]+\/([^/]+)\/pull\/(\d+)/)
	return m ? `${m[1]}#${m[2]}` : url
}

const MINUTE = 60_000
// Agents renew a held lease about once an hour (docs/leases.md); the card says when the next renew is due.
export const RENEW_EVERY_MINUTES = 60

export type ClaimTime = {
	late: boolean
	// the words before the time: "renews 15:41", "ends 18:41", "renewal late, ends 18:41"
	words: 'renews' | 'ends' | 'renewal late, ends'
	at: string
}

// claimTime says when a held lease next needs its holder. It is late in its last renewal window: the last hour before
// its end, or the last quarter of a shorter term, where a renew that has not come means the lease is about to lapse.
export function claimTime(l: Lease, now: Date): ClaimTime {
	const last = Date.parse(l.events.filter(e => e.kind === 'renewed').at(-1)?.created_at ?? l.created_at)
	const end = Date.parse(l.expires_at)
	const lateFrom = end - Math.min(60 * MINUTE, (end - last) / 4)
	if (now.getTime() >= lateFrom) return {late: true, words: 'renewal late, ends', at: l.expires_at}
	const renews = last + RENEW_EVERY_MINUTES * MINUTE
	if (now.getTime() < renews && renews < lateFrom) return {late: false, words: 'renews', at: new Date(renews).toISOString()}
	return {late: false, words: 'ends', at: l.expires_at}
}

// A claim that lapsed with work outstanding: "Claim lapsed 14:02, T3, 2 PRs open".
export function lapseText(lapse: {holder: string, lapsed_at: string, prs_done: number, prs_total: number}, now: Date): string {
	const open = Math.max(0, lapse.prs_total - lapse.prs_done)
	const prs = open ? `, ${open} ${open === 1 ? 'PR' : 'PRs'} open` : ''
	return `Claim lapsed ${when(lapse.lapsed_at, now)}, ${holderParts(lapse.holder).machine}${prs}`
}

// What a failed Extend or Release leaves true, read from the board as it is after the failure.
export function afterFailure(verb: 'Extend' | 'Release', l: Lease | undefined, e: unknown, now: Date): string {
	if (l?.ended_at && (l.state === 'lapsed' || l.state === 'released')) {
		return `The lease ${l.state === 'lapsed' ? 'lapsed' : 'was released'} at ${when(l.ended_at, now)}. Nothing was ${verb === 'Extend' ? 'extended' : 'released'}.`
	}
	const detail = e instanceof Error ? e.message : String(e)
	return `${verb} did not go through: ${detail}.${l ? ` The lease still ends ${clock(l.expires_at)}.` : ''}`
}

// The question Release asks in place: back to Ready, or released and then moved where the owner sent it.
export function releaseQuestion(ref: string, to?: string): string {
	return to && to !== 'Ready' ? `Release ${ref} and move it to ${to}?` : `Release ${ref} to Ready?`
}

// The paths a lease or a parked request is limited to, or none when it covers its whole repos.
export function scopedPaths(x: {paths?: string[]}): string[] {
	return x.paths?.includes('*') ? [] : x.paths ?? []
}

// The server's PathsOverlap: the same path, or one inside the other.
function pathsOverlap(a: string[], b: string[]): boolean {
	if (!a.length || !b.length) return true
	return a.some(x => b.some(y => x === y || x.startsWith(`${y}/`) || y.startsWith(`${x}/`)))
}

// Whether a parked request waits behind a held lease, by the server's rule: the lease it named, or else any lease of
// another thread on its repos and paths. A request to wake on review does not wait behind a lease in review.
function waitsBehind(w: LeaseWaiter, l: Lease): boolean {
	if (w.state !== 'waiting') return false
	if (l.state !== 'active' && (l.state !== 'review' || w.wake_on === 'review')) return false
	if (w.blocked_by_lease_id) return w.blocked_by_lease_id === l.id
	if (w.blocked_by_session_id || (w.thread_id && w.thread_id === l.thread_id)) return false
	return l.repos.some(r => w.repos.includes(r)) && pathsOverlap(scopedPaths(w), scopedPaths(l))
}

// The held leases a parked request waits behind.
export function blockers(w: LeaseWaiter, board: LeaseBoard | undefined): Lease[] {
	return (board?.leases ?? []).filter(l => waitsBehind(w, l))
}

// The parked requests waiting on a held lease.
export function waitingOn(l: Lease, board: LeaseBoard | undefined): LeaseWaiter[] {
	return (board?.waiters ?? []).filter(w => waitsBehind(w, l))
}

// What a parked request waits for: "sweep/fleet-block and 2 more", '' when no held lease is in its way.
export function waitsOn(w: LeaseWaiter, board: LeaseBoard | undefined): string {
	const [first, ...more] = blockers(w, board)
	if (!first) return w.state === 'waiting' && w.blocked_by_session_id ? `session ${w.blocked_by_session_id}` : ''
	const name = first.sweep ? `sweep/${first.sweep}` : first.title
	return more.length ? `${name} and ${more.length} more` : name
}

const EVENT_TEXT: Record<string, string> = {
	acquired: 'Acquired',
	renewed: 'Renewed',
	review: 'Stack merged, watching the deploy',
	released: 'Released',
	lapsed: 'Lapsed: not renewed in time',
	cleared: 'Lapse cleared by the owner',
}

export function eventText(kind: string, note: string, l: Lease): string {
	if (kind === 'progress') return note
	if (kind === 'scoped') return note.replace(/^paths: /, 'Scope is now ').replace(/ \*$/, ' the whole repo')
	if (kind === 'acquired') return `Acquired ${l.repos.length} ${l.repos.length === 1 ? 'repo' : 'repos'}`
	return EVENT_TEXT[kind] ?? kind
}
