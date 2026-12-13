<template>
	<!-- Fork: Move to, the way to move an item that needs no drag (the folded Duo shows one column at a time). -->
	<div class="work-move">
		<ReleaseAsk
			v-if="asking"
			:question="releaseQuestion(itemRef, asking.title)"
			:busy="moving !== 0"
			@keep="keep"
			@release="go(asking)"
		/>
		<ul
			v-else
			class="work-move__list"
			:aria-label="`Move ${itemRef} to`"
		>
			<li
				v-for="b in buckets"
				:key="b.id"
			>
				<button
					class="lease-btn"
					type="button"
					:disabled="moving !== 0 || b.id === current"
					:aria-current="b.id === current ? 'true' : undefined"
					:aria-busy="moving === b.id || undefined"
					@click="pick(b)"
				>
					{{ moving === b.id ? `Moving to ${b.title}…` : b.title }}
				</button>
			</li>
		</ul>
		<p
			v-if="failure"
			class="lease-alert"
			role="alert"
		>
			{{ failure }}
		</p>
	</div>
</template>

<script setup lang="ts">
import {ref} from 'vue'

import type {Task} from '@/client/generated'
import type {Lease} from '@/client/queries/leases'
import {CLAIM_COLUMNS, useWorkColumns, useWorkMove} from '@/client/queries/work'
import ReleaseAsk from '@/components/leases/ReleaseAsk.vue'
import {releaseQuestion} from '@/components/leases/leaseText'

type Column = {id: number, title: string}

const props = defineProps<{
	task: Task
	itemRef: string
	// the column the item is in now
	current: number
	claim?: Lease
}>()

const emit = defineEmits<{moved: []}>()

const {view, buckets} = useWorkColumns(() => props.task.project_id ?? 0)
const moveItem = useWorkMove()

const asking = ref<Column | null>(null)
const moving = ref(0)
const failure = ref('')

// A claimed item leaves Doing and Review only by releasing its claim, so Release's question comes first.
function pick(b: Column) {
	failure.value = ''
	if (props.claim && !CLAIM_COLUMNS.includes(b.title)) {
		asking.value = b
		return
	}
	go(b)
}

function keep() {
	asking.value = null
}

async function go(b: Column) {
	if (!view.value?.id) return
	moving.value = b.id
	failure.value = await moveItem({
		project: props.task.project_id ?? 0,
		view: view.value.id,
		task: props.task,
		ref: props.itemRef,
		bucket: b,
		claim: props.claim,
	})
	moving.value = 0
	asking.value = null
	if (!failure.value) emit('moved')
}
</script>

<style lang="scss" scoped src="../leases/lease.scss" />

<style lang="scss" scoped>
.work-move {
	display: flex;
	flex-direction: column;
	gap: 8px;
}

.work-move__list {
	display: flex;
	flex-wrap: wrap;
	gap: 8px;
	margin: 0;
	padding: 0;
	list-style: none;

	// the column it is in: the current place, in the lens
	.lease-btn[aria-current] {
		background: var(--lens);
		color: var(--accent);
		opacity: 1;
	}
}
</style>
