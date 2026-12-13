<template>
	<section
		v-if="item"
		class="work-claim"
		aria-labelledby="work-claim-label"
	>
		<p
			id="work-claim-label"
			class="lease-label"
		>
			{{ label }}
		</p>

		<dl
			v-if="claim || item.prs.length"
			class="lease-group"
		>
			<template v-if="claim">
				<div class="lease-row">
					<dt>Holder</dt>
					<dd>{{ claim.holder }}</dd>
				</div>
				<div
					v-if="claim.thread_url"
					class="lease-row"
				>
					<dt>Thread</dt>
					<dd>
						<a
							:href="claim.thread_url"
							target="_blank"
							rel="noopener noreferrer"
						>Open thread</a>
					</dd>
				</div>
				<div class="lease-row">
					<dt>Lease</dt>
					<dd class="lease-row__tags">
						<span class="lease-tag">#{{ claim.id }}</span>
						<span
							v-for="repo in claim.repos"
							:key="repo"
							class="lease-tag is-repo"
						>{{ repo }}</span>
					</dd>
				</div>
				<div class="lease-row">
					<dt>Ends</dt>
					<dd>{{ clock(claim.expires_at) }}{{ renewed ? ` · renewed ${renewed} ago` : '' }}</dd>
				</div>
			</template>
			<div
				v-if="item.prs.length"
				class="lease-row"
			>
				<dt>Pull requests</dt>
				<dd class="work-claim__prs">
					<a
						v-for="url in item.prs"
						:key="url"
						:href="url"
						target="_blank"
						rel="noopener noreferrer"
					>{{ prName(url) }}</a>
				</dd>
			</div>
		</dl>

		<div
			v-if="claim || (item.bucket === 'inbox' && readyBucket)"
			class="lease-actions"
		>
			<button
				v-if="!claim"
				class="lease-btn"
				type="button"
				:disabled="busy"
				@click="run(markReady)"
			>
				Ready for agents
			</button>
			<template v-else>
				<button
					class="lease-btn"
					type="button"
					:disabled="busy"
					@click="run(extend)"
				>
					Extend 1 h
				</button>
				<button
					class="lease-btn is-danger"
					type="button"
					:disabled="busy"
					@click="run(release)"
				>
					Release
				</button>
			</template>
		</div>
		<p
			v-if="claim"
			class="lease-note"
		>
			Release ends the claim now: its repos are free and the item goes back to Ready.
		</p>
	</section>
</template>

<script setup lang="ts">
import {useQuery} from '@tanstack/vue-query'
import {computed, ref} from 'vue'

import type {Task} from '@/client/generated'
import {bucketsQuery} from '@/client/queries/kanban'
import {useExtendLeaseMutation} from '@/client/queries/leases'
import {useMoveTaskMutation} from '@/client/queries/taskMutations'
import {useClaimForTask, useUnclaimWorkMutation, workItemQuery} from '@/client/queries/work'
import {clock, oneHourMore, renewedAgo} from '@/components/leases/leaseText'
import {useGlobalNow} from '@/composables/useGlobalNow'
import {useProjects} from '@/composables/useProjects'
import {PROJECT_VIEW_KINDS} from '@/constants/projectView'

const props = defineProps<{
	task: Task
}>()

const {now} = useGlobalNow()
const taskId = computed(() => props.task.id ?? 0)
const projectId = computed(() => props.task.project_id ?? 0)

const {data: item, refetch} = useQuery(computed(() => workItemQuery(taskId.value)))
const claim = useClaimForTask(taskId, true)
const renewed = computed(() => claim.value ? renewedAgo(claim.value, now.value) : '')

const label = computed(() => {
	if (claim.value) return claim.value.state === 'review' ? 'Claimed · watching deploy' : 'Claimed'
	if (item.value?.bucket === 'inbox') return 'Inbox · agents cannot claim it yet'
	if (item.value?.bucket === 'ready') return 'Ready · an agent may claim it'
	if (item.value?.bucket === 'done') return 'Done'
	return 'Not claimed'
})

// "home-microservices#861" for a GitHub pull request, else the whole URL.
function prName(url: string): string {
	const m = url.match(/github\.com\/[^/]+\/([^/]+)\/pull\/(\d+)/)
	return m ? `${m[1]}#${m[2]}` : url
}

// The Work board's kanban and its Ready column, for "Ready for agents".
const projectList = useProjects()
const kanbanView = computed(() => projectList.projects[projectId.value]?.views.find(v =>
	v.view_kind === PROJECT_VIEW_KINDS.KANBAN && v.bucket_configuration_mode === 'manual'))
const {data: buckets} = useQuery(computed(() => bucketsQuery(projectId.value, kanbanView.value?.id ?? 0)))
const readyBucket = computed(() => buckets.value?.find(b => b.title === 'Ready'))

const moveTask = useMoveTaskMutation()
const extendLease = useExtendLeaseMutation()
const unclaim = useUnclaimWorkMutation()
const busy = ref(false)

async function run(action: () => Promise<unknown>) {
	busy.value = true
	try {
		await action()
	} catch {
		// the mutation has shown the error
	} finally {
		busy.value = false
	}
}

async function markReady() {
	const view = kanbanView.value?.id
	const bucket = readyBucket.value?.id
	if (!view || !bucket) return
	await moveTask.mutateAsync({project: projectId.value, view, bucket, task: props.task})
	await refetch()
}

async function extend() {
	if (claim.value) await extendLease.mutateAsync({id: claim.value.id, ttlMinutes: oneHourMore(claim.value)})
}

async function release() {
	await unclaim.mutateAsync({taskId: taskId.value})
}
</script>

<style lang="scss" scoped src="../leases/lease.scss" />

<style lang="scss" scoped>
.work-claim {
	display: flex;
	flex-direction: column;
	gap: 10px;
	max-inline-size: 560px;
	margin-block: 12px;
}

.work-claim__prs {
	display: flex;
	flex-direction: column;
	align-items: flex-end;
	gap: 4px;
}
</style>
