<template>
	<Teleport to="body">
		<div
			class="lease-veil ui-fade"
			@click="emit('close')"
		/>
		<aside
			ref="sheet"
			class="lease-sheet ui-rise-in"
			role="dialog"
			aria-modal="true"
			:aria-label="item.title"
			tabindex="-1"
			@keydown.esc="emit('close')"
		>
			<div class="lease-sheet__head">
				<p class="lease-label">
					{{ label }}
				</p>
				<button
					class="lease-btn is-disc"
					type="button"
					aria-label="Close"
					@click="emit('close')"
				>
					✕
				</button>
			</div>
			<h3 class="lease-sheet__title">
				{{ item.title }}
			</h3>

			<dl class="lease-group">
				<div class="lease-row">
					<dt>Holder</dt>
					<dd>{{ item.holder }}</dd>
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
				<template v-if="lease">
					<div
						v-if="lease.sweep"
						class="lease-row"
					>
						<dt>Stack</dt>
						<dd class="is-mono">
							sweep/{{ lease.sweep }}
						</dd>
					</div>
					<div
						v-if="held"
						class="lease-row"
					>
						<dt>Ends</dt>
						<dd>{{ clock(lease.expires_at) }}{{ lastRenewed ? ` · renewed ${lastRenewed} ago` : '' }}</dd>
					</div>
					<div
						v-else
						class="lease-row"
					>
						<dt>{{ lease.state === 'lapsed' ? 'Lapsed' : 'Released' }}</dt>
						<dd>{{ clock(lease.ended_at) }} · held {{ duration(lease.created_at, lease.ended_at ? new Date(lease.ended_at) : now) }}</dd>
					</div>
					<div
						v-if="prs"
						class="lease-row"
					>
						<dt>Pull requests</dt>
						<dd>{{ prs }}</dd>
					</div>
					<div
						v-if="held"
						class="lease-row"
					>
						<dt>Waiting on it</dt>
						<dd>{{ waiting.length === 1 ? '1 agent' : `${waiting.length} agents` }}</dd>
					</div>
				</template>
				<div
					v-else
					class="lease-row"
				>
					<dt>Parked</dt>
					<dd>{{ clock(item.created_at) }} · {{ duration(item.created_at, now) }} ago</dd>
				</div>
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

			<div class="lease-actions">
				<a
					v-if="item.thread_url"
					class="lease-btn"
					:href="item.thread_url"
					target="_blank"
					rel="noopener noreferrer"
				>Open thread</a>
				<template v-if="lease && held">
					<button
						class="lease-btn"
						type="button"
						:disabled="busy"
						@click="extend"
					>
						Extend 1 h
					</button>
					<button
						class="lease-btn is-danger"
						type="button"
						:disabled="busy"
						@click="release"
					>
						Release
					</button>
				</template>
			</div>
			<p
				v-if="lease && held"
				class="lease-note"
			>
				Release frees every repo now: the owner's override for a stuck lease.
			</p>
		</aside>
	</Teleport>
</template>

<script setup lang="ts">
import {computed, onMounted, ref, useTemplateRef} from 'vue'

import {type Lease, type LeaseBoard, type LeaseWaiter, useExtendLeaseMutation, useReleaseLeaseMutation} from '@/client/queries/leases'
import {useGlobalNow} from '@/composables/useGlobalNow'
import {clock, duration, eventText, isWaiter, oneHourMore, prsText, renewedAgo, waitingOn} from './leaseText'

const props = defineProps<{
	item: Lease | LeaseWaiter
	board: LeaseBoard | undefined
}>()

const emit = defineEmits<{close: []}>()

const {now} = useGlobalNow()
const sheet = useTemplateRef<HTMLElement>('sheet')
onMounted(() => sheet.value?.focus())

const lease = computed(() => isWaiter(props.item) ? undefined : props.item)
const held = computed(() => lease.value?.state === 'active' || lease.value?.state === 'review')
const prs = computed(() => lease.value ? prsText(lease.value) : '')
const waiting = computed(() => lease.value ? waitingOn(lease.value, props.board) : [])
const label = computed(() => {
	if (!lease.value) return 'Waiting'
	return lease.value.sweep ? `Lease · sweep/${lease.value.sweep}` : `Lease · ${lease.value.state}`
})
const lastRenewed = computed(() => lease.value ? renewedAgo(lease.value, now.value) : '')

const releaseLease = useReleaseLeaseMutation()
const extendLease = useExtendLeaseMutation()
const busy = ref(false)

async function release() {
	if (!lease.value) return
	busy.value = true
	try {
		await releaseLease.mutateAsync({id: lease.value.id})
		emit('close')
	} catch {
		return
	} finally {
		busy.value = false
	}
}

async function extend() {
	if (!lease.value) return
	busy.value = true
	try {
		await extendLease.mutateAsync({id: lease.value.id, ttlMinutes: oneHourMore(lease.value)})
	} catch {
		return
	} finally {
		busy.value = false
	}
}
</script>

<style lang="scss" scoped src="./lease.scss" />

<style lang="scss" scoped>
.lease-veil {
	position: fixed;
	inset: 0;
	z-index: 10000;
	background: color-mix(in srgb, var(--bg) 40%, transparent);
}

// The one glass surface on its screen: dense glass, a sheet's corner, beside the board on a desktop and up from the
// foot on a phone, clear of the system's insets either way.
.lease-sheet {
	position: fixed;
	z-index: 10001;
	inset-block-start: max(16px, env(safe-area-inset-top));
	max-block-size: calc(100dvh - 32px);
	inset-inline-end: max(16px, env(safe-area-inset-right));
	inline-size: min(400px, calc(100vw - 32px));
	overflow-y: auto;
	display: flex;
	flex-direction: column;
	gap: 14px;
	padding: 20px;
	border-radius: var(--r-xl);
	background: var(--glass-dense);
	backdrop-filter: var(--glass-filter);
	box-shadow: var(--glass-shadow);
	color: var(--fg);
	outline: none;

	@media (width <= 599px) {
		inset-block: auto max(8px, env(safe-area-inset-bottom));
		inset-inline: max(8px, env(safe-area-inset-left)) max(8px, env(safe-area-inset-right));
		inline-size: auto;
		max-block-size: calc(100dvh - 48px);
	}
}

.lease-sheet__head {
	display: flex;
	justify-content: space-between;
	align-items: center;
	gap: 8px;
}

.lease-sheet__title {
	margin: 0;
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
