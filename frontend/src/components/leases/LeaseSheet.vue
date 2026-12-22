<template>
	<FloatSheet
		:label="item.title"
		:return-to="returnTo"
		@close="emit('close')"
	>
		<div class="lease-sheet__head">
			<h3 class="lease-sheet__title">
				{{ item.title }}
			</h3>
			<button
				ref="closeButton"
				class="lease-btn is-disc"
				type="button"
				aria-label="Close"
				@click="emit('close')"
			>
				<Icon icon="times" />
			</button>
		</div>

		<dl class="lease-group">
			<div class="lease-row">
				<dt>Holder</dt>
				<dd class="lease-holder">
					<span
						class="lease-mark"
						aria-hidden="true"
					>{{ who.mark }}</span>
					<a
						v-if="item.thread_url"
						:href="item.thread_url"
						target="_blank"
						rel="noopener noreferrer"
					><span class="is-sr-only">{{ who.machine }}, </span>{{ who.name }}</a>
					<span v-else><span class="is-sr-only">{{ who.machine }}, </span>{{ who.name }}</span>
				</dd>
			</div>
			<div class="lease-row">
				<dt>Repos</dt>
				<dd class="lease-row__tags">
					<span
						v-for="repo in item.repos"
						:key="repo"
						class="lease-tag is-repo"
					>{{ repo }}</span>
				</dd>
			</div>
			<div
				v-if="paths.length"
				class="lease-row"
			>
				<dt>Paths</dt>
				<dd class="lease-row__tags">
					<span
						v-for="path in paths"
						:key="path"
						class="lease-tag is-repo"
					>{{ path }}</span>
				</dd>
			</div>
			<template v-if="lease">
				<div
					v-if="lease.branch"
					class="lease-row"
				>
					<dt>Branch</dt>
					<dd class="is-mono">
						{{ lease.branch }}
					</dd>
				</div>
				<div
					v-if="lease.sweep"
					class="lease-row"
				>
					<dt>Stack</dt>
					<dd class="is-mono">
						sweep/{{ lease.sweep }}
					</dd>
				</div>
				<template v-if="held && time">
					<div
						class="lease-row"
						:class="{'is-late': time.late}"
					>
						<dt>{{ time.words === 'renews' ? 'Renews' : 'Ends' }}</dt>
						<dd>
							<Icon
								v-if="time.late"
								icon="exclamation-circle"
							/>
							{{ time.late ? 'Renewal late,' : '' }}
							<time :datetime="time.at">{{ clock(time.at) }}</time>
						</dd>
					</div>
					<div
						v-if="lastRenewed"
						class="lease-row"
					>
						<dt>Renewed</dt>
						<dd>{{ lastRenewed }} ago</dd>
					</div>
				</template>
				<div
					v-else
					class="lease-row"
					:class="{'is-late': lease.state === 'lapsed'}"
				>
					<dt>{{ lease.state === 'lapsed' ? 'Lapsed' : 'Released' }}</dt>
					<dd>
						<time :datetime="lease.ended_at">{{ lease.ended_at ? when(lease.ended_at, now) : '' }}</time>
					</dd>
				</div>
				<div
					v-if="!held"
					class="lease-row"
				>
					<dt>Held</dt>
					<dd>{{ duration(lease.created_at, lease.ended_at ? new Date(lease.ended_at) : now) }}</dd>
				</div>
				<div
					v-if="prs"
					class="lease-row"
				>
					<dt>Pull requests</dt>
					<dd>{{ prs }}</dd>
				</div>
				<div
					v-if="lease.pr_url"
					class="lease-row"
				>
					<dt>Latest pull request</dt>
					<dd>
						<a
							:href="lease.pr_url"
							target="_blank"
							rel="noopener noreferrer"
						>{{ prName(lease.pr_url) }}</a>
					</dd>
				</div>
				<div
					v-if="held"
					class="lease-row"
				>
					<dt>Waiting on it</dt>
					<dd>{{ waiting.length === 1 ? '1 agent' : `${waiting.length} agents` }}</dd>
				</div>
			</template>
			<template v-else>
				<div class="lease-row">
					<dt>Parked</dt>
					<dd><time :datetime="item.created_at">{{ when(item.created_at, now) }}</time></dd>
				</div>
				<div
					v-if="item.state === 'ready_to_wake'"
					class="lease-row"
				>
					<dt>Free, agent not told yet</dt>
					<dd><time :datetime="item.ready_at">{{ item.ready_at ? when(item.ready_at, now) : '' }}</time></dd>
				</div>
				<template v-else>
					<div class="lease-row">
						<dt>Waiting</dt>
						<dd>{{ duration(item.created_at, now) }}</dd>
					</div>
					<div
						v-if="behind"
						class="lease-row"
					>
						<dt>Waits on</dt>
						<dd>{{ behind }}</dd>
					</div>
				</template>
			</template>
		</dl>

		<ol
			v-if="lease && lease.events.length"
			class="lease-timeline"
		>
			<li
				v-for="(e, i) in lease.events"
				:key="i"
			>
				<time :datetime="e.created_at">{{ clock(e.created_at) }}</time>
				<span>{{ eventText(e.kind, e.note, lease) }}</span>
			</li>
		</ol>

		<template v-if="lease && held">
			<ReleaseAsk
				v-if="asking"
				:question="question"
				:busy="busy === 'release'"
				@keep="keep"
				@release="release"
			/>
			<div
				v-else
				class="lease-actions"
			>
				<button
					class="lease-btn"
					type="button"
					:disabled="busy !== '' && busy !== 'extend'"
					:aria-disabled="busy === 'extend' || undefined"
					:aria-busy="busy === 'extend' || undefined"
					@click="extend"
				>
					{{ busy === 'extend' ? 'Extending…' : 'Extend 1 h' }}
				</button>
				<button
					ref="releaseButton"
					class="lease-btn is-danger is-end"
					type="button"
					:disabled="busy !== ''"
					@click="asking = true"
				>
					Release
				</button>
			</div>
		</template>
		<p
			v-if="failure"
			class="lease-alert"
			role="alert"
		>
			{{ failure }}
		</p>
	</FloatSheet>
</template>

<script setup lang="ts">
import {computed, nextTick, ref, useTemplateRef} from 'vue'

import {type Lease, type LeaseBoard, type LeaseWaiter, useExtendLeaseMutation, useReleaseLeaseMutation} from '@/client/queries/leases'
import {useGlobalNow} from '@/composables/useGlobalNow'
import FloatSheet from './FloatSheet.vue'
import ReleaseAsk from './ReleaseAsk.vue'
import {
	afterFailure,
	claimTime,
	clock,
	duration,
	eventText,
	holderParts,
	isWaiter,
	oneHourMore,
	prName,
	prsText,
	renewedAgo,
	scopedPaths,
	waitingOn,
	waitsOn,
	when,
} from './leaseText'

const props = defineProps<{
	item: Lease | LeaseWaiter
	board: LeaseBoard | undefined
	returnTo?: HTMLElement | null
}>()

const emit = defineEmits<{close: []}>()

const {now} = useGlobalNow()

const lease = computed(() => isWaiter(props.item) ? undefined : props.item)
const held = computed(() => lease.value?.state === 'active' || lease.value?.state === 'review')
const paths = computed(() => scopedPaths(props.item))
const behind = computed(() => isWaiter(props.item) ? waitsOn(props.item, props.board) : '')
const who = computed(() => holderParts(props.item.holder))
const time = computed(() => lease.value && held.value ? claimTime(lease.value, now.value) : undefined)
const prs = computed(() => lease.value ? prsText(lease.value) : '')
const waiting = computed(() => lease.value ? waitingOn(lease.value, props.board) : [])
const lastRenewed = computed(() => lease.value ? renewedAgo(lease.value, now.value) : '')
// A work claim's lease is titled "SL-12: <title>"; Release sends that item back to Ready.
const question = computed(() => {
	const ref = lease.value?.work_item ? lease.value.title.split(':')[0] : ''
	if (ref) return `Release ${ref} to Ready?`
	const n = props.item.repos.length
	return `Release this lease and free its ${n === 1 ? 'repo' : `${n} repos`} now?`
})

const releaseLease = useReleaseLeaseMutation()
const extendLease = useExtendLeaseMutation()
const busy = ref<'' | 'extend' | 'release'>('')
const asking = ref(false)
const failure = ref('')
const releaseButton = useTemplateRef<HTMLButtonElement>('releaseButton')
const closeButton = useTemplateRef<HTMLButtonElement>('closeButton')

// Keep (or Esc), or a Release that failed, gives focus back to Release, or to Close once the lease has ended.
async function keep() {
	asking.value = false
	await nextTick()
	;(releaseButton.value ?? closeButton.value)?.focus()
}

// The board has been read again by the time a mutation fails, so the lease here is what is true now.
function failed(verb: 'Extend' | 'Release', e: unknown) {
	failure.value = afterFailure(verb, lease.value, e, now.value)
}

// One request at a time: the busy button keeps the focus, and a second press does nothing.
async function release() {
	if (!lease.value || busy.value) return
	busy.value = 'release'
	failure.value = ''
	try {
		await releaseLease.mutateAsync({id: lease.value.id, taskId: lease.value.work_item || undefined})
		emit('close')
	} catch (e) {
		failed('Release', e)
		keep()
	} finally {
		busy.value = ''
	}
}

async function extend() {
	if (!lease.value || busy.value) return
	busy.value = 'extend'
	failure.value = ''
	try {
		await extendLease.mutateAsync({id: lease.value.id, ttlMinutes: oneHourMore(lease.value)})
	} catch (e) {
		failed('Extend', e)
	} finally {
		busy.value = ''
	}
}
</script>

<style lang="scss" scoped src="./lease.scss" />

<style lang="scss" scoped>
.lease-sheet__head {
	display: flex;
	justify-content: space-between;
	align-items: flex-start;
	gap: 8px;
}

.lease-sheet__title {
	margin: 0;
	padding-block-start: 6px;
	font: 600 20px / 1.25 var(--disp);
	overflow-wrap: anywhere;
}

.lease-timeline {
	display: flex;
	flex-direction: column;
	gap: 10px;
	margin: 0;
	padding: 0;
	list-style: none;
	font-size: var(--fs-meta);

	li {
		display: grid;
		grid-template-columns: 52px 1fr;
		gap: 8px;
		color: var(--muted);
	}

	time {
		color: var(--faint);
		font-variant-numeric: tabular-nums;
	}
}
</style>
