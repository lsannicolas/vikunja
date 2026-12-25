import type {ResolvedRequestOptions} from '@/client/generated/client/types.gen'

// The server remembers what a create made by the id in this header, for the same person, path and body
// (pkg/routes/remember_creates.go). Sending the id again after no answer came gets that answer, not a second copy.
// It remembers nothing of a create it refused, so the id is as good as new then.
export const CREATE_ID_HEADER = 'Idempotency-Key'

// What was sent with which id and has no answer yet.
const sent = new Map<string, string>()
// Which id to use again, by what was sent and failed.
const failed = new Map<string, string>()

// Not crypto.randomUUID, which needs https.
export const newCreateId = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), byte => byte.toString(16).padStart(2, '0')).join('')

/** For every request before it is sent. */
export function giveCreateAnId(request: Request, {serializedBody}: ResolvedRequestOptions): Request {
	const isFile = serializedBody !== undefined && typeof serializedBody !== 'string'
	// New tasks come with an id of their own, which outlives the page (composables/useUnsentTasks.ts).
	if (request.method !== 'POST' || isFile || request.headers.has(CREATE_ID_HEADER)) return request
	const what = `${request.url} ${serializedBody ?? ''}`
	const id = failed.get(what) ?? newCreateId()
	// Taken out, so that the same thing asked for twice at once is still made twice.
	failed.delete(what)
	sent.set(id, what)
	const headers = new Headers(request.headers)
	headers.set(CREATE_ID_HEADER, id)
	return new Request(request, {headers})
}

/** For every answer once it was read to its end. */
export function createAnswered(response: Response, request: Request): Response {
	if (response.ok) {
		sent.delete(request.headers.get(CREATE_ID_HEADER) ?? '')
		// After another change the same thing sent again may well be wanted twice.
		if (request.method !== 'GET') failed.clear()
	}
	return response
}

/** For every request that failed, with or without an answer. */
export function createFailed(request: Request | undefined) {
	const id = request?.headers.get(CREATE_ID_HEADER) ?? ''
	const what = sent.get(id)
	if (what === undefined) return
	sent.delete(id)
	failed.set(what, id)
}
