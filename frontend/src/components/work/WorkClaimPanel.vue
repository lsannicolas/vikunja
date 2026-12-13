<template>
	<section
		v-if="item"
		class="work-claim"
		:aria-label="`Claim on ${item.ref}`"
	>
		<dl
			v-if="claim || lapse || item.prs.length"
			class="lease-group"
		>
			<template v-if="claim && time">
				<div class="lease-row">
					<dt>Holder</dt>
					<dd class="lease-holder">
						<span
							class="lease-mark"
							aria-hidden="true"
						>{{ who.mark }}</span>
						<a
							v-if="claim.thread_url"
							:href="claim.thread_url"
							target="_blank"
							rel="noopener noreferrer"
						><span class="is-sr-only">{{ who.machine }}, </span>{{ who.name }}</a>
						<span v-else><span class="is-sr-only">{{ who.machine }}, </span>{{ who.name }}</span>
					</dd>
				</div>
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
				<div class="lease-row">
					<dt>Claimed</dt>
					<dd><time :datetime="claim.created_at">{{ when(claim.created_at, now) }}</time></dd>
				</div>
				<div
					v-if="claim.state === 'review'"
					class="lease-row"
				>
					<dt>Stage</dt>
					<dd>Stack merged, watching the deploy</dd>
				</div>
			</template>
			<template v-else-if="lapse">
				<div class="lease-row is-late">
					<dt>Claim lapsed</dt>
					<dd>
						<Icon icon="exclamation-circle" />
						<time :datetime="lapse.lapsed_at">{{ when(lapse.lapsed_at, now) }}</time>
					</dd>
				</div>
				<div class="lease-row">
					<dt>Holder</dt>
					<dd class="lease-holder">
						<span
							class="lease-mark"
							aria-hidden="true"
						>{{ lapsedWho.mark }}</span>
						<a
							v-if="lapse.thread_url"
							:href="lapse.thread_url"
							target="_blank"
							rel="noopener noreferrer"
						><span class="is-sr-only">{{ lapsedWho.machine }}, </span>{{ lapsedWho.name }}</a>
						<span v-else><span class="is-sr-only">{{ lapsedWho.machine }}, </span>{{ lapsedWho.name }}</span>
					</dd>
				</div>
			</template>
			<div
				v-if="item.prs.length"
				class="lease-row"
			>
				<dt>Pull requests</dt>
				<dd>
					<ul class="work-claim__prs">
						<li
							v-for="url in item.prs"
							:key="url"
						>
							<a
								:href="url"
								target="_blank"
								rel="noopener noreferrer"
							>{{ prName(url) }}</a>
						</li>
					</ul>
					<span
						v-if="merged"
						class="work-claim__merged"
					>{{ merged }}</span>
				</dd>
			</div>
		</dl>

		<ReleaseAsk
			v-if="asking && claim"
			:question="releaseQuestion(item.ref)"
			:busy="busy === 'release'"
			@keep="keep"
			@release="release"
		/>
		<div
			v-else
			class="lease-actions"
		>
			<button
				v-if="!claim && item.bucket === 'inbox' && readyBucket"
				class="lease-btn is-lit"
				type="button"
				:disabled="busy !== ''"
				:aria-busy="busy === 'ready' || undefined"
				@click="markReady"
			>
				{{ busy === 'ready' ? 'Moving to Ready…' : 'Ready for agents' }}
			</button>
			<button
				v-if="claim"
				class="lease-btn"
				type="button"
				:disabled="busy !== ''"
				:aria-busy="busy === 'extend' || undefined"
				@click="extend"
			>
				{{ busy === 'extend' ? 'Extending…' : 'Extend 1 h' }}
			</button>
			<button
				v-if="lapse && !claim"
				class="lease-btn"
				type="button"
				:disabled="busy !== ''"
				:aria-busy="busy === 'clear' || undefined"
				@click="clearLapse"
			>
				{{ busy === 'clear' ? 'Clearing…' : 'Clear lapse' }}
			</button>
			<button
				v-if="current"
				class="lease-btn"
				type="button"
				:disabled="busy !== ''"
				:aria-expanded="moving"
				:aria-controls="moveId"
				@click="moving = !moving"
			>
				Move to…
			</button>
			<button
				v-if="claim"
				ref="releaseButton"
				class="lease-btn is-danger is-end"
				type="button"
				:disabled="busy !== ''"
				@click="asking = true"
			>
				Release
			</button>
		</div>
		<WorkMove
			v-if="moving && current"
			:id="moveId"
			:task="task"
			:item-ref="item.ref"
			:current="current"
			:claim="claim"
			@moved="moving = false; refetch()"
		/>
		<p
			v-if="failure"
			class="lease-alert"
			role="alert"
		>
			{{ failure }}
		</p>
	</section>
</template>

<script setup lang="ts">
import {useQuery} from '@tanstack/vue-query'
import {computed, nextTick, ref, useId, useTemplateRef} from 'vue'

import type {Task} from '@/client/generated'
import {useExtendLeaseMutation, useReleaseLeaseMutation} from '@/client/queries/leases'
import {useMoveTaskMutation} from '@/client/queries/taskMutations'
import {type WorkItem, moveFailure, useClearLapseMutation, useWorkClaim, useWorkColumns, workItemQuery} from '@/client/queries/work'
import ReleaseAsk from '@/components/leases/ReleaseAsk.vue'
import {claimTime, clock, holderParts, oneHourMore, releaseQuestion, when} from '@/components/leases/leaseText'
import {useGlobalNow} from '@/composables/useGlobalNow'
import WorkMove from './WorkMove.vue'

const props = defineProps<{
	task: Task
}>()

const {now} = useGlobalNow()
const taskId = computed(() => props.task.id ?? 0)
const projectId = computed(() => props.task.project_id ?? 0)

const {data: item, refetch} = useQuery(computed(() => workItemQuery(taskId.value)))
// The held claim comes from the lease board, which has its renewals; the lapse from the item, which has every claim.
const {claim} = useWorkClaim(taskId, true)
const lapse = computed(() => claim.value ? undefined : item.value?.lapsed)
const time = computed(() => claim.value ? claimTime(claim.value, now.value) : undefined)
const who = computed(() => holderParts(claim.value?.holder ?? ''))
const lapsedWho = computed(() => holderParts(lapse.value?.holder ?? ''))
const merged = computed(() => {
	const c = claim.value ?? lapse.value
	return c && c.prs_total > 0 ? `${c.prs_done} of ${c.prs_total} merged` : ''
})

// "home-microservices#861" for a GitHub pull request, else the whole URL.
function prName(url: string): string {
	const m = url.match(/github\.com\/[^/]+\/([^/]+)\/pull\/(\d+)/)
	return m ? `${m[1]}#${m[2]}` : url
}

const {view, buckets} = useWorkColumns(projectId)
const readyBucket = computed(() => buckets.value.find(b => b.title === 'Ready'))
const current = computed(() => buckets.value.find(b => b.title.toLowerCase() === item.value?.bucket)?.id ?? 0)
const bucketTitle = (it: WorkItem | undefined) => buckets.value.find(b => b.title.toLowerCase() === it?.bucket)?.title ?? 'its column'

const moveTask = useMoveTaskMutation()
const extendLease = useExtendLeaseMutation()
const releaseLease = useReleaseLeaseMutation()
const clearMutation = useClearLapseMutation()
const busy = ref<'' | 'ready' | 'extend' | 'release' | 'clear'>('')
const asking = ref(false)
const moving = ref(false)
const failure = ref('')
const moveId = useId()
const releaseButton = useTemplateRef<HTMLButtonElement>('releaseButton')

async function keep() {
	asking.value = false
	await nextTick()
	releaseButton.value?.focus()
}

// What a failed Extend or Release leaves true, from the item as the server has it now.
async function failed(verb: 'Extend' | 'Release', e: unknown) {
	const {data: after} = await refetch()
	const ref = item.value?.ref ?? ''
	const nothing = verb === 'Extend' ? 'Nothing was extended.' : 'Nothing was released.'
	if (after && !after.claim) {
		failure.value = after.lapsed
			? `The claim lapsed at ${when(after.lapsed.lapsed_at, now.value)}; ${ref} is back in ${bucketTitle(after)}. ${nothing}`
			: `The claim had already ended; ${ref} is in ${bucketTitle(after)}. ${nothing}`
		return
	}
	const detail = e instanceof Error ? e.message : String(e)
	failure.value = `${verb} did not go through: ${detail}.${claim.value ? ` The claim still ends ${clock(claim.value.expires_at)}.` : ''}`
}

async function run(kind: typeof busy.value, action: () => Promise<unknown>, onError: (e: unknown) => Promise<void> | void) {
	busy.value = kind
	failure.value = ''
	try {
		await action()
	} catch (e) {
		await onError(e)
	} finally {
		busy.value = ''
	}
}

function markReady() {
	const bucket = readyBucket.value
	if (!view.value?.id || !bucket) return
	return run('ready',
		() => moveTask.mutateAsync({project: projectId.value, view: view.value!.id!, bucket: bucket.id, task: props.task, quiet: true})
			.then(() => refetch()),
		e => { failure.value = moveFailure(item.value?.ref ?? '', 'Ready', e, false) })
}

function extend() {
	const c = claim.value
	if (!c) return
	return run('extend', () => extendLease.mutateAsync({id: c.id, ttlMinutes: oneHourMore(c)}), e => failed('Extend', e))
}

// Release ends exactly the claim on screen: if it lapsed and another agent claimed the item since, that claim stays.
async function release() {
	const c = claim.value
	if (!c) return
	await run('release', () => releaseLease.mutateAsync({id: c.id}), e => failed('Release', e))
	asking.value = false
}

function clearLapse() {
	return run('clear', () => clearMutation.mutateAsync({taskId: taskId.value}), e => {
		failure.value = `Clear did not go through: ${e instanceof Error ? e.message : String(e)}.`
	})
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
	margin: 0;
	padding: 0;
	list-style: none;
}

// On a touch screen each PR link is its own 44 px target, stacked without overlap.
@media (pointer: coarse) {
	.work-claim__prs {
		gap: 0;

		a {
			display: inline-flex;
			align-items: center;
			min-block-size: 44px;
			padding-block: 0;
			margin-block: 0;
		}
	}
}

.work-claim__merged {
	display: block;
	margin-block-start: 4px;
	color: var(--muted);
	font-size: var(--fs-meta);
}
</style>
