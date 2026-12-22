// Fork (lsannicolas/vikunja): what the Work board shows on a card after a drag, shared by the board and the card
// face: Release's question when a claimed card was dragged out of Doing or Review, or why the server refused a move.
// One board is open at a time, so the state is the module's.
import {ref, type InjectionKey, type ComputedRef} from 'vue'

import type {Task} from '@/client/generated'

export const moveButtonKey: InjectionKey<ComputedRef<((id: number, button: HTMLElement) => void) | undefined>> = Symbol('moveButton')

export type CardAsk = {
	project: number
	view: number
	task: Task
	bucket: {id: number, title: string}
}

const ask = ref<CardAsk | null>(null)
const notice = ref<{taskId: number, text: string} | null>(null)

export function useWorkBoardState() {
	return {
		ask,
		notice,
		askRelease(a: CardAsk) {
			notice.value = null
			ask.value = a
		},
		keep() {
			ask.value = null
		},
		// A notice stays until the next drag or until the board closes.
		say(taskId: number, text: string) {
			notice.value = {taskId, text}
		},
		clear() {
			ask.value = null
			notice.value = null
		},
	}
}
