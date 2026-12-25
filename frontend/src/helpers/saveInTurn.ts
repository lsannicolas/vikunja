interface Turn {
	newest: string
	next?: () => Promise<void>
	done: Promise<void>
}

// Shared by all pages: one that is opened again waits for the save its last visit left behind.
const turns = new Map<string, Turn>()

/**
 * Sends one version of a text at a time, so an older one can never arrive last. What comes in
 * during a save waits for it, and only the newest of that is sent. Fails when the last one fails.
 */
export function saveInTurn(key: string, text: string, send: () => Promise<void>): Promise<void> {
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
				await send()
			} catch (error) {
				if (!turn.next) throw error
			}
		}
	} finally {
		turns.delete(key)
	}
}
