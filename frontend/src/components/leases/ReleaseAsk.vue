<template>
	<!-- Fork: Release asks in place. Keep has the focus, so a stray Enter keeps the claim; Esc keeps it too. While it
	releases, Release keeps the focus and says so. -->
	<div
		class="release-ask"
		role="group"
		:aria-labelledby="questionId"
		@keydown.esc.stop.prevent="emit('keep')"
		@click.stop
	>
		<p
			:id="questionId"
			class="release-ask__question"
		>
			{{ question }}
		</p>
		<div class="lease-actions">
			<button
				ref="keep"
				class="lease-btn"
				type="button"
				:disabled="busy"
				@click="emit('keep')"
			>
				Keep
			</button>
			<button
				class="lease-btn is-danger"
				type="button"
				:aria-disabled="busy || undefined"
				:aria-busy="busy || undefined"
				@click="busy || emit('release')"
			>
				{{ busy ? 'Releasing…' : 'Release' }}
			</button>
		</div>
	</div>
</template>

<script setup lang="ts">
import {onMounted, useId, useTemplateRef} from 'vue'

defineProps<{
	question: string
	busy?: boolean
}>()

const emit = defineEmits<{keep: [], release: []}>()

const questionId = useId()
const keep = useTemplateRef<HTMLButtonElement>('keep')
onMounted(() => keep.value?.focus())
</script>

<style lang="scss" scoped src="./lease.scss" />

<style lang="scss" scoped>
.release-ask {
	display: flex;
	flex-direction: column;
	gap: 8px;
}

.release-ask__question {
	margin: 0;
	color: var(--fg);
	font: 600 var(--fs-body) / 1.35 var(--sans);
}
</style>
