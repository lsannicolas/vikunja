import type {AgentSession} from '@/client/queries/sessions'
import {scopedPaths} from '@/components/leases/leaseText'

type Scope = Pick<AgentSession, 'id' | 'state' | 'repo' | 'paths'>

// The list response omits overlaps. Compare normalized paths at directory boundaries.
export function overlappingIds(sessions: Scope[]): Set<number> {
	const ids = new Set<number>()
	const active = sessions.filter(s => s.state === 'active')
	for (const [index, session] of active.entries()) {
		const a = scopedPaths(session)
		for (const other of active.slice(index + 1)) {
			if (other.repo !== session.repo) continue
			const b = scopedPaths(other)
			if (!a.length || !b.length || a.some(x => b.some(y => x === y || x.startsWith(y + '/') || y.startsWith(x + '/')))) {
				ids.add(session.id)
				ids.add(other.id)
			}
		}
	}
	return ids
}

export function webLink(url?: string): string | undefined {
	return url && /^https?:\/\//i.test(url) && URL.canParse(url) ? url : undefined
}
