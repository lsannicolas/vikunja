<!-- Fork: Slate's colophon in place of "Powered by Vikunja": the origin, the licence and where the source is (AGPL-3.0). -->
<template>
	<p class="menu-bottom-link">
		{{ $t('misc.forkOf') }}<br>
		<i18n-t
			keypath="misc.licenseAndSource"
			scope="global"
		>
			<template #source>
				<BaseButton :href="SOURCE_URL">
					{{ $t('misc.source') }}
				</BaseButton>
			</template>
		</i18n-t>
	</p>
</template>

<script setup lang="ts">
import BaseButton from '@/components/base/BaseButton.vue'
import {SOURCE_URL} from '@/branding'
</script>

<style lang="scss">
.menu-bottom-link {
	color: var(--text-light);
	text-align: center;
	display: block;
	padding-block-start: 1rem;
	padding-block-end: 1rem;
	font-size: .8rem;
}
</style>
