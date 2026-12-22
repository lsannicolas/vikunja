<script setup lang="ts">
import type {Label} from '@/client/generated'
import {useLabelStyles} from '@/composables/useLabelStyles'

defineProps<{
	label: Label
}>()

const {getLabelStyles} = useLabelStyles()
</script>

<template>
	<span
		:key="label.id"
		:style="getLabelStyles(label)"
		class="tag"
	>
		<!-- Fork: a repo label reads as the repo's name, as on the Work cards. -->
		<span>{{ label.title?.replace(/^repo:(?=.)/, '') }}</span>
	</span>
</template>
