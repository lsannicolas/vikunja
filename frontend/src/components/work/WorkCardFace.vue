<template>
	<div class="lease-face">
		<div class="lease-face__meta">
			<span class="work-ref">{{ itemRef }}</span>
			<!-- In the line's own colour: a priority is not something the owner must act on (house rule 3). -->
			<span v-if="task.priority > 0">{{ PRIORITY_WORDS[task.priority] }}</span>
			<button
				v-if="moveButton"
				class="lease-btn work-move-button"
				type="button"
				:aria-label="`Move ${itemRef}`"
				@pointerdown.stop
				@touchstart.stop
				@click.stop="moveButton(task.id, $event.currentTarget as HTMLElement)"
			>
				Move
			</button>
		</div>

		<h3 class="lease-face__title">
			<!-- A plain click bubbles to the card, which opens the task; ctrl and meta open a tab without marking it done. -->
			<RouterLink
				:to="{name: 'task.detail', params: {id: task.id}}"
				class="work-title"
				draggable="false"
				@click.exact.prevent
				@click.ctrl.stop
				@click.meta.stop
			>
				{{ task.title }}
			</RouterLink>
		</h3>

		<div
			v-if="repos.length"
			class="lease-face__meta"
		>
			<span
				v-for="repo in repos.slice(0, MAX_REPOS)"
				:key="repo"
				class="lease-tag is-repo"
			>{{ repo }}</span>
			<span
				v-if="repos.length > MAX_REPOS"
				class="lease-tag"
			>+{{ repos.length - MAX_REPOS }}</span>
		</div>

		<template v-if="claim">
			<p
				v-if="progress"
				class="lease-face__meta"
			>
				{{ progress }}
			</p>
			<div
				v-if="claim.prs_total > 0"
				class="lease-meter"
				role="meter"
				:aria-valuenow="claim.prs_done"
				aria-valuemin="0"
				:aria-valuemax="claim.prs_total"
				:aria-label="prsText(claim)"
			>
				<i :style="{inlineSize: `${Math.min(100, 100 * claim.prs_done / claim.prs_total)}%`}" />
			</div>
			<p class="lease-face__who">
				<span
					class="lease-mark"
					aria-hidden="true"
				>{{ who.mark }}</span>
				<span class="lease-face__name"><span class="is-sr-only">{{ who.machine }}, </span>{{ who.name }}</span>
				<span
					v-if="time"
					class="lease-face__when"
					:class="{'is-late': time.late}"
				>
					<Icon
						v-if="time.late"
						icon="exclamation-circle"
					/>
					{{ time.words }}&nbsp;<time :datetime="time.at">{{ clock(time.at) }}</time>
				</span>
			</p>
		</template>
		<!-- Done holds finished work only: a lapse there needs nothing more. -->
		<p
			v-else-if="lapse && !task.done"
			class="lease-face__note is-late"
		>
			<Icon icon="exclamation-circle" />
			{{ lapseText(lapse, now) }}
		</p>

		<ReleaseAsk
			v-if="ask"
			class="work-card__ask"
			:question="releaseQuestion(itemRef, ask.bucket.title)"
			:busy="releasing"
			@keep="keep()"
			@release="releaseAndMove"
		/>
		<p
			v-if="notice"
			class="lease-alert work-card__notice"
			role="alert"
		>
			{{ notice }}
		</p>
	</div>
</template>

<script setup lang="ts">
import {computed, inject, ref} from 'vue'

import type {Lease} from '@/client/queries/leases'
import type {TaskResponse} from '@/client/queries/tasks'
import {type WorkLapse, useWorkMove} from '@/client/queries/work'
import ReleaseAsk from '@/components/leases/ReleaseAsk.vue'
import {cardBeside, claimTime, clock, focusCard, holderParts, lapseText, prsText, releaseQuestion} from '@/components/leases/leaseText'
import {useGlobalNow} from '@/composables/useGlobalNow'
import {getTaskIdentifier} from '@/helpers/task'
import {moveButtonKey, useWorkBoardState} from './workBoardState'

const props = defineProps<{
	task: TaskResponse
	claim: Lease | undefined
	lapse: WorkLapse | undefined
}>()

const MAX_REPOS = 3
// Vikunja's priorities 1 to 5 (src/constants/priorities.ts), as words.
const PRIORITY_WORDS = ['', 'Low priority', 'Medium priority', 'High priority', 'Urgent', 'Do now']
const {now} = useGlobalNow()

const itemRef = computed(() => getTaskIdentifier(props.task))
// An item's repos are its labels named repo:<name>.
const repos = computed(() => props.task.labels.flatMap(l => l.title?.startsWith('repo:') ? [l.title.slice(5)] : []))
const who = computed(() => holderParts(props.claim?.holder ?? ''))
const time = computed(() => props.claim ? claimTime(props.claim, now.value) : undefined)
const progress = computed(() => {
	if (!props.claim) return ''
	const prs = prsText(props.claim)
	if (props.claim.state !== 'review') return prs
	return prs ? `${prs}, watching the deploy` : 'Watching the deploy'
})

// A drag of a claimed card out of Doing or Review asks Release's question here; a refused move says why.
const board = useWorkBoardState()
const moveButton = inject(moveButtonKey, undefined)
const ask = computed(() => board.ask.value?.task.id === props.task.id ? board.ask.value : null)
const notice = computed(() => board.notice.value?.taskId === props.task.id ? board.notice.value.text : '')
const moveItem = useWorkMove()
const releasing = ref(false)

// Keep (or Esc) and a finished release give focus back to the card, found again wherever it now is.
function keep(beside?: number) {
	board.keep()
	focusCard(props.task.id, beside)
}

async function releaseAndMove() {
	const a = ask.value
	if (!a || releasing.value) return
	const beside = cardBeside(props.task.id)
	releasing.value = true
	const failure = await moveItem({...a, ref: itemRef.value, claim: props.claim})
	releasing.value = false
	keep(beside)
	if (failure) board.say(props.task.id, failure)
}
</script>

<style lang="scss" scoped src="../leases/lease.scss" />

<style lang="scss" scoped>
.work-move-button {
	position: relative;
	z-index: 2;
	margin-inline-start: auto;
	min-block-size: 44px;
	min-inline-size: 44px;
}

.work-ref {
	color: var(--muted);
	font: 500 var(--fs-label) / 1.4 var(--mono);
}

.work-title {
	color: inherit;
}

// Above the touch handle that covers the card, so its buttons take a tap.
.work-card__ask {
	position: relative;
	z-index: 2;
	padding-block-start: 4px;
}
</style>
