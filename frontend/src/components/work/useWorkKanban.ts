// Fork (lsannicolas/vikunja): what the kanban view does differently on the Work board (docs/work.md, Web UI). The
// view calls these few hooks; everything else about the Work board stays Vikunja's own.
import {useQuery, useQueryClient} from '@tanstack/vue-query'
import {useMediaQuery} from '@vueuse/core'
import {computed, onBeforeUnmount, ref, toValue, watch, type MaybeRefOrGetter, type Ref} from 'vue'

import type {BucketResponse} from '@/client/queries/kanban'
import {LEASE_BOARD_TITLE, leaseBoardQuery, refreshBoards, type Lease} from '@/client/queries/leases'
import type {TaskResponse} from '@/client/queries/tasks'
import {CLAIM_COLUMNS, WORK_ADD_COLUMNS, WORK_EMPTY, WORK_IDENTIFIER, heldClaim, moveFailure} from '@/client/queries/work'
import {type CollapsedBuckets, hasSavedCollapsedBucketState} from '@/helpers/saveCollapsedBucketState'
import {getTaskIdentifier} from '@/helpers/task'
import {useWorkBoardState} from './workBoardState'

const LONG_PRESS_MS = 500
const PRESS_SLOP_PX = 10

export function useWorkKanban(opts: {
	identifier: MaybeRefOrGetter<string | undefined>
	title: MaybeRefOrGetter<string | undefined>
	projectId: MaybeRefOrGetter<number>
	viewId: MaybeRefOrGetter<number>
	doneBucketId: MaybeRefOrGetter<number | undefined>
	collapsedBuckets: Ref<CollapsedBuckets>
}) {
	const onWorkBoard = computed(() => toValue(opts.identifier) === WORK_IDENTIFIER)
	const onAgentBoard = computed(() => onWorkBoard.value || toValue(opts.title) === LEASE_BOARD_TITLE)
	// Under 600 px one column shows at a time, so a drag cannot reach another column: a long press opens Move to.
	const narrow = useMediaQuery('(max-width: 599px)')
	const workOnePane = computed(() => onWorkBoard.value && narrow.value)
	const {data: leaseBoard} = useQuery(leaseBoardQuery(onWorkBoard))
	const cards = useWorkBoardState()
	const qc = useQueryClient()
	onBeforeUnmount(cards.clear)

	// Done holds finished work; it starts folded so Ready, Doing and Review fit beside Inbox. The view reads the saved
	// folds into a new object when the project changes, so this follows that object too.
	watch(() => [onWorkBoard.value, toValue(opts.doneBucketId), opts.collapsedBuckets.value] as const, ([work, done, folded]) => {
		if (work && done && !folded[done] && !hasSavedCollapsedBucketState(toValue(opts.projectId))) {
			opts.collapsedBuckets.value = {...folded, [done]: true}
		}
	}, {immediate: true})

	function workCanAdd(bucket: BucketResponse) {
		// The lease board's cards come from the lease API; one added by hand would stand for no lease.
		return onWorkBoard.value ? WORK_ADD_COLUMNS.includes(bucket.title) : !onAgentBoard.value
	}

	function workEmptyText(bucket: BucketResponse) {
		return onWorkBoard.value && bucket.tasks.length === 0 ? WORK_EMPTY[bucket.title] ?? '' : ''
	}

	// A claimed card dropped outside Doing and Review does not go to the server: it goes back, and its card asks
	// Release's question. True when the drop was taken over.
	function guardDrop(task: TaskResponse, to: BucketResponse): boolean {
		if (!onWorkBoard.value || CLAIM_COLUMNS.includes(to.title) || !heldClaim(leaseBoard.value, task.id)) return false
		cards.askRelease({project: toValue(opts.projectId), view: toValue(opts.viewId), task, bucket: {id: to.id, title: to.title}})
		return true
	}

	// A refused move (an agent claimed the card while it was dragged, a full column) says why on the card, and the board
	// is read again, so the card shows the claim that held it.
	function moveRefused(task: TaskResponse, to: BucketResponse, e: unknown) {
		if (!onWorkBoard.value) return
		cards.say(task.id, moveFailure(getTaskIdentifier(task), to.title, e, false))
		refreshBoards(qc)
	}

	const moveSheet = ref<{task: TaskResponse, current: number, claim: Lease | undefined, card: HTMLElement | null} | null>(null)
	let pressTimer: ReturnType<typeof setTimeout> | undefined
	let pressAt = {x: 0, y: 0}
	let pressOpened = false

	function openMove(task: TaskResponse, bucketId: number, card: HTMLElement | null) {
		moveSheet.value = {task, current: bucketId, claim: heldClaim(leaseBoard.value, task.id), card}
	}

	function pressStart(e: TouchEvent, task: TaskResponse, bucketId: number) {
		if (!workOnePane.value) return
		const touch = e.touches[0]
		pressAt = {x: touch.clientX, y: touch.clientY}
		pressOpened = false
		const card = (e.currentTarget as HTMLElement | null)?.closest<HTMLElement>('.task-item') ?? null
		clearTimeout(pressTimer)
		pressTimer = setTimeout(() => {
			pressOpened = true
			openMove(task, bucketId, card)
		}, LONG_PRESS_MS)
	}

	function pressMove(e: TouchEvent) {
		const touch = e.touches[0]
		if (Math.hypot(touch.clientX - pressAt.x, touch.clientY - pressAt.y) > PRESS_SLOP_PX) clearTimeout(pressTimer)
	}

	// The touch that opened the sheet must not also tap the veil that now lies under the finger.
	function pressEnd(e: TouchEvent) {
		clearTimeout(pressTimer)
		if (pressOpened && e.cancelable) e.preventDefault()
		pressOpened = false
	}

	return {
		onWorkBoard,
		onAgentBoard,
		workOnePane,
		workCanAdd,
		workEmptyText,
		guardDrop,
		moveRefused,
		clearCards: cards.clear,
		moveSheet,
		openMove,
		explainReadyOrder: (id: number) => cards.say(id, 'Ready is in priority order'),
		pressStart,
		pressMove,
		pressEnd,
	}
}
