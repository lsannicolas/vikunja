// Fork (lsannicolas/vikunja): words and numbers the lease card and sheet share.
import type {Lease, LeaseBoard, LeaseWaiter} from '@/client/queries/leases'

export function isWaiter(x: Lease | LeaseWaiter): x is LeaseWaiter {
	return x.state === 'waiting'
}

// "T3 thread" -> "T3", "Mac · Claude Code" -> "M"
export function holderMark(holder: string): string {
	const first = holder.trim().split(/\s+/)[0] ?? ''
	return first.length <= 2 ? first.toUpperCase() : first.charAt(0).toUpperCase()
}

export function clock(iso: string | undefined): string {
	if (!iso) return ''
	return new Date(iso).toLocaleTimeString([], {hour: '2-digit', minute: '2-digit', hourCycle: 'h23'})
}

export function duration(fromIso: string, to: Date): string {
	const minutes = Math.max(0, Math.round((to.getTime() - new Date(fromIso).getTime()) / 60_000))
	if (minutes < 60) return `${minutes} min`
	const h = Math.floor(minutes / 60)
	const m = minutes % 60
	return m ? `${h} h ${m} min` : `${h} h`
}

export function prsText(l: Lease): string {
	if (l.prs_total > 0) return `${l.prs_done} of ${l.prs_total} PRs`
	return l.prs_done > 0 ? `${l.prs_done} PRs` : ''
}

// The held leases a parked request waits behind: those holding any of its repos.
export function blockers(w: LeaseWaiter, board: LeaseBoard | undefined): Lease[] {
	return (board?.leases ?? []).filter(l =>
		(l.state === 'active' || l.state === 'review') && l.repos.some(r => w.repos.includes(r)))
}

// The parked requests waiting on a held lease.
export function waitingOn(l: Lease, board: LeaseBoard | undefined): LeaseWaiter[] {
	return (board?.waiters ?? []).filter(w => w.repos.some(r => l.repos.includes(r)))
}

const EVENT_TEXT: Record<string, string> = {
	acquired: 'Acquired',
	renewed: 'Renewed',
	review: 'Stack merged, watching the deploy',
	released: 'Released',
	lapsed: 'Lapsed: not renewed in time',
}

export function eventText(kind: string, note: string, l: Lease): string {
	if (kind === 'progress') return note
	if (kind === 'acquired') return `Acquired ${l.repos.length} ${l.repos.length === 1 ? 'repo' : 'repos'}`
	return EVENT_TEXT[kind] ?? kind
}
