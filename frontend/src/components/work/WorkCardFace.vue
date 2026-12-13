<template>
	<div class="lease-face">
		<div class="lease-face__meta">
			<span class="work-ref">{{ getTaskIdentifier(task) }}</span>
			<span
				v-if="claim"
				class="lease-tag is-accent"
			>Claimed</span>
			<PriorityLabel
				v-if="task.priority > 0"
				:priority="task.priority"
				:done="task.done"
				show-all
			/>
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
			<div
				v-if="progress"
				class="lease-face__meta"
			>
				{{ progress }}
			</div>
			<div
				v-if="claim.prs_total > 0"
				class="lease-meter"
				role="meter"
				:aria-valuenow="claim.prs_done"
				aria-valuemin="0"
				:aria-valuemax="claim.prs_total"
				:aria-label="prs"
			>
				<i :style="{inlineSize: `${Math.min(100, 100 * claim.prs_done / claim.prs_total)}%`}" />
			</div>
			<div class="lease-face__who">
				<span
					class="lease-mark"
					aria-hidden="true"
				>{{ holderMark(claim.holder) }}</span>
				<span>{{ whoLine }}</span>
			</div>
		</template>
	</div>
</template>

<script setup lang="ts">
import {computed} from 'vue'

import type {Lease} from '@/client/queries/leases'
import type {TaskResponse} from '@/client/queries/tasks'
import PriorityLabel from '@/components/tasks/partials/PriorityLabel.vue'
import {clock, holderMark, prsText, renewedAgo} from '@/components/leases/leaseText'
import {useGlobalNow} from '@/composables/useGlobalNow'
import {getTaskIdentifier} from '@/helpers/task'

const props = defineProps<{
	task: TaskResponse
	claim: Lease | undefined
}>()

const MAX_REPOS = 3
const {now} = useGlobalNow()

// An item's repos are its labels named repo:<name>.
const repos = computed(() => props.task.labels.flatMap(l => l.title?.startsWith('repo:') ? [l.title.slice(5)] : []))
const prs = computed(() => props.claim ? prsText(props.claim) : '')
const progress = computed(() => [prs.value, props.claim?.state === 'review' ? 'watching deploy' : ''].filter(Boolean).join(' · '))
const whoLine = computed(() => {
	const c = props.claim
	if (!c) return ''
	const renewed = renewedAgo(c, now.value)
	return `${c.holder} · ends ${clock(c.expires_at)}${renewed ? ` · renewed ${renewed} ago` : ''}`
})
</script>

<style lang="scss" scoped src="../leases/lease.scss" />

<style lang="scss" scoped>
.work-ref {
	color: var(--muted);
	font: 500 var(--fs-label) / 1.4 var(--mono);
}

.work-title {
	color: inherit;
}
</style>
