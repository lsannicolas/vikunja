<template>
	<article class="lease-group lease-face">
		<div class="lease-face__meta">
			<span class="lease-tag is-repo">{{ session.repo }}</span>
			<span>{{ session.branch }}</span>
			<strong
				v-if="overlap"
				class="is-late"
			>Overlapping paths</strong>
		</div>
		<h2 class="lease-face__title">
			{{ session.title }}
		</h2>
		<p class="lease-face__who">
			{{ holderWords(session.holder) }}
		</p>
		<div class="lease-face__meta">
			<span
				v-for="path in paths"
				:key="path"
				class="lease-tag is-repo"
			>{{ path }}</span>
			<span v-if="!paths.length">Whole repository</span>
		</div>
		<div class="lease-face__who">
			<span>Last heartbeat {{ when(session.last_heartbeat_at, now) }}</span>
			<span :class="{'is-late': session.state === 'lapsed'}">
				{{ session.state === 'active' ? 'Lapses' : session.state === 'lapsed' ? 'Lapsed' : 'Ended' }}
				{{ when(session.ended_at ?? session.expires_at, now) }}
			</span>
		</div>
		<div
			v-for="handoff in open"
			:key="handoff.id"
			class="handoff"
		>
			<div class="lease-face__who">
				Open handoff from {{ holderWords(handoff.from_holder) }}
			</div>
			<strong>{{ handoff.title }}</strong>
			<div>{{ handoff.ask }}</div>
		</div>
		<div class="lease-actions">
			<a
				v-if="pr"
				class="lease-btn"
				:href="pr"
				target="_blank"
				rel="noopener noreferrer"
			>{{ prName(pr) }}</a>
			<a
				v-if="thread"
				class="lease-btn"
				:href="thread"
				target="_blank"
				rel="noopener noreferrer"
			>Thread</a>
			<button
				v-if="session.state === 'active' && !asking"
				ref="end"
				class="lease-btn"
				type="button"
				@click="ask"
			>
				End session
			</button>
		</div>
		<div
			v-if="asking"
			role="group"
			:aria-labelledby="question"
			@keydown.esc.stop.prevent="keep"
		>
			<p
				:id="question"
				role="alert"
			>
				{{ conflict ? 'This session still has open handoffs. End anyway?' : 'End this session?' }}
			</p>
			<p
				v-if="error && !conflict"
				class="lease-alert"
				role="alert"
			>
				Could not end the session. Try again.
			</p>
			<div class="lease-actions">
				<button
					ref="cancel"
					class="lease-btn"
					type="button"
					:disabled="isPending"
					@click="keep"
				>
					Keep
				</button>
				<button
					class="lease-btn"
					type="button"
					:aria-disabled="isPending"
					@click="confirmEnd"
				>
					{{ isPending ? 'Ending…' : conflict ? 'End anyway' : 'End session' }}
				</button>
			</div>
		</div>
	</article>
</template>

<script setup lang="ts">
import {useNow} from '@vueuse/core'
import {computed, nextTick, ref, useId, useTemplateRef} from 'vue'

import {ApiError} from '@/client/problem'
import {type AgentSession, useEndSessionMutation} from '@/client/queries/sessions'
import {holderWords, prName, scopedPaths, when} from '@/components/leases/leaseText'
import {webLink} from './sessionText'

const {session, overlap} = defineProps<{session: AgentSession, overlap: boolean}>()
const paths = computed(() => scopedPaths(session))
const open = computed(() => session.handoffs.filter(h => h.status === 'open'))
const pr = computed(() => webLink(session.pr_url))
const thread = computed(() => webLink(session.thread_url))
const now = useNow({interval: 60_000})

const {mutateAsync, isPending, error, reset} = useEndSessionMutation()
// Kept while End anyway runs, so its question does not change back.
const conflict = ref(false)
const asking = ref(false)
const question = useId()
const end = useTemplateRef<HTMLButtonElement>('end')
const cancel = useTemplateRef<HTMLButtonElement>('cancel')

function ask() {
	asking.value = true
	nextTick(() => cancel.value?.focus())
}

function keep() {
	if (isPending.value) return
	reset()
	conflict.value = false
	asking.value = false
	nextTick(() => end.value?.focus())
}

async function confirmEnd(e: MouseEvent) {
	if (isPending.value) return
	// The list is read again before this resolves, and by then the card and its focus are gone.
	const heading = (e.currentTarget as HTMLElement).closest('.sessions')?.querySelector<HTMLElement>('h1')
	try {
		await mutateAsync({id: session.id, force: conflict.value})
	} catch (cause) {
		conflict.value = cause instanceof ApiError && cause.status === 409 && 'open_handoffs' in cause
		ask()
		return
	}
	heading?.focus()
}
</script>

<style lang="scss" scoped src="../leases/lease.scss" />

<style lang="scss" scoped>
.lease-face {
	padding: 16px;
	overflow-wrap: anywhere;
}

.handoff {
	padding-inline-start: 12px;
	border-inline-start: 2px solid var(--sep);
	white-space: pre-wrap;
}

.lease-btn {
	min-inline-size: 0;
	max-inline-size: 100%;
	min-block-size: 44px;
}
</style>
