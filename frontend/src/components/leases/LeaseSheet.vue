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
				<p class="lease-sheet__label">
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
							class="lease-tag"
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

			<div class="lease-sheet__actions">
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
				class="lease-sheet__note"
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
import {clock, duration, eventText, isWaiter, prsText, waitingOn} from './leaseText'

const props = defineProps<{
	item: Lease | LeaseWaiter
	board: LeaseBoard | undefined
}>()

const emit = defineEmits<{close: []}>()

const MAX_TTL_MINUTES = 480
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
const lastRenewed = computed(() => {
	const r = lease.value?.events.filter(e => e.kind === 'renewed').at(-1)
	return r ? duration(r.created_at, now.value) : ''
})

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
	const left = Math.max(0, Math.round((new Date(lease.value.expires_at).getTime() - Date.now()) / 60_000))
	busy.value = true
	try {
		await extendLease.mutateAsync({id: lease.value.id, ttlMinutes: Math.min(MAX_TTL_MINUTES, left + 60)})
	} catch {
		return
	} finally {
		busy.value = false
	}
}
</script>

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

.lease-sheet__label {
	margin: 0;
	color: var(--faint);
	font: 600 var(--fs-label) / 1.3 var(--sans);
	overflow-wrap: anywhere;
}

.lease-sheet__title {
	margin: 0;
	font: 600 20px / 1.25 var(--disp);
	overflow-wrap: anywhere;
}

.lease-group {
	margin: 0;
	border-radius: var(--r-group);
	background: var(--card-2);
	overflow: hidden;
}

.lease-row {
	display: flex;
	justify-content: space-between;
	gap: 12px;
	padding: 11px 14px;
	font-size: var(--fs-body);

	& + & {
		border-block-start: 1px solid var(--sep);
	}

	dt {
		flex: none;
		color: var(--muted);
	}

	dd {
		margin: 0;
		text-align: end;
		overflow-wrap: anywhere;
	}

	.is-mono {
		font-family: var(--mono);
		font-size: var(--fs-meta);
	}
}

.lease-row__tags {
	display: flex;
	flex-wrap: wrap;
	justify-content: flex-end;
	gap: 5px;
}

.lease-tag {
	padding: 2px 7px;
	border-radius: var(--r-xs);
	background: var(--lens-soft);
	color: var(--muted);
	font: 500 var(--fs-label) / 1.4 var(--mono);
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

.lease-sheet__actions {
	display: flex;
	flex-wrap: wrap;
	gap: 8px;
}

.lease-sheet__note {
	margin: 0;
	color: var(--faint);
	font-size: var(--fs-label);
}

.lease-btn {
	display: inline-flex;
	align-items: center;
	justify-content: center;
	min-block-size: var(--ctl);
	padding: 0 14px;
	border: 0;
	border-radius: var(--r);
	background: var(--lens-soft);
	color: var(--fg);
	font: 600 var(--fs-meta) / 1 var(--disp);
	text-decoration: none;
	cursor: pointer;

	&:hover {
		background: var(--lens);
		color: var(--fg);
	}

	&:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}

	&:disabled {
		opacity: .55;
		cursor: default;
	}

	&.is-danger {
		background: transparent;
		box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--danger) 60%, transparent);
		color: var(--danger);
	}

	&.is-disc {
		inline-size: var(--ctl);
		padding: 0;
		border-radius: 50%;
	}

	// a touch screen: a 44 px target, drawn thin
	@media (pointer: coarse) {
		border: 0 solid transparent;
		border-block-width: var(--ctl-band);
		border-radius: var(--round);
		background-clip: padding-box;

		&.is-disc {
			border-width: var(--ctl-band);
		}
	}
}
</style>
