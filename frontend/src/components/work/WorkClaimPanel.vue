<template>
	<section
		v-if="item"
		ref="panel"
		class="work-claim"
		:aria-label="`Claim on ${item.ref}`"
		tabindex="-1"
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
			:question="releaseQuestion(item.ref, asking)"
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
				:disabled="busy !== '' && busy !== 'ready'"
				:aria-disabled="busy === 'ready' || undefined"
				:aria-busy="busy === 'ready' || undefined"
				@click="markReady"
			>
				{{ busy === 'ready' ? 'Moving to Ready…' : 'Ready for agents' }}
			</button>
			<button
				v-if="claim"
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
				v-if="lapse && !claim"
				class="lease-btn"
				type="button"
				:disabled="busy !== '' && busy !== 'clear'"
				:aria-disabled="busy === 'clear' || undefined"
				:aria-busy="busy === 'clear' || undefined"
				@click="clearLapse"
			>
				{{ busy === 'clear' ? 'Clearing…' : 'Clear lapse' }}
			</button>
			<button
				v-if="configStore.task_comments_enabled && item.notes_count > 0"
				class="lease-btn"
				type="button"
				@click="emit('comments')"
			>
				Comments ({{ item.notes_count }})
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
				@click="ask('Ready')"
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
			@moved="moved"
		/>
		<p
			v-if="failure"
			class="lease-alert"
			role="alert"
		>
			{{ failure }}
		</p>
		<p
			class="work-claim__status"
			role="status"
			v-text="status"
		/>
	</section>
</template>

<script setup lang="ts">
import {useQuery} from '@tanstack/vue-query'
import {computed, nextTick, ref, useId, useTemplateRef} from 'vue'

import type {Task} from '@/client/generated'
import {useConfigStore} from '@/stores/config'
import {useExtendLeaseMutation, useReleaseLeaseMutation} from '@/client/queries/leases'
import {useMoveTaskMutation} from '@/client/queries/taskMutations'
import {
	CLAIM_COLUMNS, type WorkItem, moveFailure, useClearLapseMutation, useWorkClaim, useWorkColumns, useWorkMove, workItemQuery,
} from '@/client/queries/work'
import ReleaseAsk from '@/components/leases/ReleaseAsk.vue'
import {claimTime, clock, holderParts, oneHourMore, prName, releaseQuestion, when} from '@/components/leases/leaseText'
import {useGlobalNow} from '@/composables/useGlobalNow'
import WorkMove from './WorkMove.vue'

const props = defineProps<{
	task: Task
}>()

const emit = defineEmits<{comments: []}>()
const configStore = useConfigStore()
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

const {view, buckets} = useWorkColumns(projectId)
const readyBucket = computed(() => buckets.value.find(b => b.title === 'Ready'))
const current = computed(() => buckets.value.find(b => b.title.toLowerCase() === item.value?.bucket)?.id ?? 0)
const bucketTitle = (it: WorkItem | undefined) => buckets.value.find(b => b.title.toLowerCase() === it?.bucket)?.title ?? 'its column'

const moveTask = useMoveTaskMutation()
const moveItem = useWorkMove()
const extendLease = useExtendLeaseMutation()
const releaseLease = useReleaseLeaseMutation()
const clearMutation = useClearLapseMutation()
const busy = ref<'' | 'ready' | 'extend' | 'release' | 'clear'>('')
// The column Release's question sends the item to, empty when nothing asks: Ready for Release itself, any other
// column for a move out of Doing and Review asked from elsewhere on the page.
const asking = ref('')
const moving = ref(false)
const failure = ref('')
// What the last action left true, once the button that did it has gone.
const status = ref('')
const moveId = useId()
const panel = useTemplateRef<HTMLElement>('panel')
const releaseButton = useTemplateRef<HTMLButtonElement>('releaseButton')
let askedFrom: HTMLElement | null = null

function ask(to: string, from: Element | null = null) {
	askedFrom = from instanceof HTMLElement ? from : null
	moving.value = false
	asking.value = to
}

// Keep (or Esc) gives focus back to what asked, or to Release when that is gone or hidden (a closed menu's item).
async function keep() {
	asking.value = ''
	await nextTick()
	askedFrom?.focus()
	if (!askedFrom || document.activeElement !== askedFrom) (releaseButton.value ?? panel.value)?.focus()
}

// The page's other ways out of Doing and Review for a claimed item (Mark task done! and its shortcut, the bucket
// picker) ask Release's question here instead of being refused. True when it asked: the caller then does nothing.
function releaseFirst(to: string, from: Element | null = document.activeElement): boolean {
	if (!item.value || !claim.value || CLAIM_COLUMNS.includes(to) || !buckets.value.some(b => b.title === to)) return false
	ask(to, from)
	return true
}
defineExpose({releaseFirst})

// An action whose button goes away says what it left true, and focus moves to the panel instead of the page.
function settled(text: string) {
	status.value = text
	panel.value?.focus()
}

function moved(to: string, released: boolean) {
	moving.value = false
	refetch()
	settled(`${released ? 'Released. ' : ''}${item.value?.ref} is in ${to}.`)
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

// One request at a time. The button that sent it keeps the focus and says it is busy, so a second press does nothing.
async function run(kind: typeof busy.value, action: () => Promise<unknown>, onError: (e: unknown) => Promise<void> | void) {
	if (busy.value) return
	busy.value = kind
	failure.value = ''
	status.value = ''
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
	return run('ready', async () => {
		await moveTask.mutateAsync({project: projectId.value, view: view.value!.id!, bucket: bucket.id, task: props.task, quiet: true})
		await refetch()
		settled(`${item.value?.ref} is in Ready.`)
	}, e => { failure.value = moveFailure(item.value?.ref ?? '', 'Ready', e, false) })
}

function extend() {
	const c = claim.value
	if (!c) return
	return run('extend', () => extendLease.mutateAsync({id: c.id, ttlMinutes: oneHourMore(c)}), e => failed('Extend', e))
}

// Release ends exactly the claim on screen: if it lapsed and another agent claimed the item since, that claim stays.
// Asked on the way to another column, it then moves the item there.
async function release() {
	const c = claim.value
	if (!c) return
	const to = asking.value === 'Ready' ? undefined : buckets.value.find(b => b.title === asking.value)
	await run('release', async () => {
		if (to && view.value?.id) {
			failure.value = await moveItem({project: projectId.value, view: view.value.id, task: props.task, ref: item.value?.ref ?? '', bucket: to, claim: c})
			await refetch()
			if (!failure.value) settled(`Released. ${item.value?.ref} is in ${to.title}.`)
			return
		}
		await releaseLease.mutateAsync({id: c.id, taskId: c.work_item})
		const {data: after} = await refetch()
		settled(`Released. ${item.value?.ref} is back in ${bucketTitle(after)}.`)
	}, e => failed('Release', e))
	asking.value = ''
	if (failure.value) panel.value?.focus()
}

function clearLapse() {
	return run('clear', async () => {
		await clearMutation.mutateAsync({taskId: taskId.value})
		settled('Lapse cleared.')
	}, e => {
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

// On a touch screen each PR link keeps the row's 44 px hit area drawn as a line of text, so the first sits on its
// label's line; the gap keeps the stacked targets from overlapping.
@media (pointer: coarse) {
	.work-claim__prs {
		gap: 24px;
	}
}

.work-claim:focus-visible {
	outline: 2px solid var(--accent);
	outline-offset: 4px;
	border-radius: var(--r-group);
}

.work-claim__status {
	margin: 0;
	color: var(--muted);
	font-size: var(--fs-meta);

	// Empty, it stays in the page, so a screen reader hears what arrives, but takes no room in the column.
	&:empty {
		position: absolute;
	}
}

.work-claim__merged {
	display: block;
	margin-block-start: 4px;
	color: var(--muted);
	font-size: var(--fs-meta);
}
</style>
