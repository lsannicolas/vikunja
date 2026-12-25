import {translatedError} from '@/message'

type Send = (signal: AbortSignal) => Promise<void>

interface Turn {
	newest: string
	next?: Send
	done: Promise<void>
}

// A connection can hang without ever failing. What was typed since must not wait for it.
const ANSWER_LIMIT = 60_000

// Shared by all pages: one that is opened again waits for the save its last visit left behind.
const turns = new Map<string, Turn>()

/**
 * Sends one version of a text at a time, so an older one can never arrive last. What comes in
 * during a save waits for it, and only the newest of that is sent. Fails when the last one fails,
 * also when it is not answered within a minute.
 */
export function saveInTurn(key: string, text: string, send: Send): Promise<void> {
	const running = turns.get(key)
	if (running) {
		if (running.newest !== text) {
			running.newest = text
			running.next = send
		}
		return running.done
	}

	const turn: Turn = {newest: text, next: send, done: Promise.resolve()}
	turns.set(key, turn)
	turn.done = run(key, turn)
	return turn.done
}

/** The newest text that was handed over and is not answered yet. */
export function textOnItsWay(key: string): string | undefined {
	return turns.get(key)?.newest
}

async function run(key: string, turn: Turn) {
	try {
		while (turn.next) {
			const send = turn.next
			turn.next = undefined
			try {
				await answered(send)
			} catch (error) {
				if (!turn.next) throw error
			}
		}
	} finally {
		turns.delete(key)
	}
}

async function answered(send: Send) {
	const request = new AbortController()
	let limit: ReturnType<typeof setTimeout> | undefined
	try {
		await Promise.race([send(request.signal), new Promise<never>((_, reject) => {
			limit = setTimeout(() => {
				const cause = translatedError('misc.saveNotAnswered')
				request.abort(cause)
				reject(cause)
			}, ANSWER_LIMIT)
		})])
	} finally {
		clearTimeout(limit)
	}
}
