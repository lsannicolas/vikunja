<template>
	<!-- Fork: a long press on a Work card where one column shows at a time (under 600 px) opens Move to. -->
	<FloatSheet
		:label="`Move ${itemRef}`"
		:return-to="returnTo"
		@close="emit('close')"
	>
		<div class="move-sheet__head">
			<h3 class="move-sheet__title">
				<span class="work-ref">{{ itemRef }}</span>
				{{ task.title }}
			</h3>
			<button
				class="lease-btn is-disc"
				type="button"
				aria-label="Close"
				@click="emit('close')"
			>
				<Icon icon="times" />
			</button>
		</div>
		<WorkMove
			:task="task"
			:item-ref="itemRef"
			:current="current"
			:claim="claim"
			@moved="emit('close')"
		/>
	</FloatSheet>
</template>

<script setup lang="ts">
import {computed} from 'vue'

import type {Lease} from '@/client/queries/leases'
import type {TaskResponse} from '@/client/queries/tasks'
import FloatSheet from '@/components/leases/FloatSheet.vue'
import {getTaskIdentifier} from '@/helpers/task'
import WorkMove from './WorkMove.vue'

const props = defineProps<{
	task: TaskResponse
	// the column the card is in
	current: number
	claim: Lease | undefined
	returnTo?: HTMLElement | null
}>()

const emit = defineEmits<{close: []}>()

const itemRef = computed(() => getTaskIdentifier(props.task))
</script>

<style lang="scss" scoped src="../leases/lease.scss" />

<style lang="scss" scoped>
.move-sheet__head {
	display: flex;
	justify-content: space-between;
	align-items: flex-start;
	gap: 8px;
}

.move-sheet__title {
	display: flex;
	flex-direction: column;
	gap: 4px;
	margin: 0;
	padding-block-start: 6px;
	font: 600 20px / 1.25 var(--disp);
	overflow-wrap: anywhere;
}

.work-ref {
	color: var(--muted);
	font: 500 var(--fs-label) / 1.4 var(--mono);
}
</style>
