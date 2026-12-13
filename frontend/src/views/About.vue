<template>
	<Modal
		variant="hint-modal"
		@close="goBack()"
	>
		<Card
			class="has-no-shadow"
			:title="$t('about.title')"
			:padding="false"
			:show-close="true"
			@close="goBack()"
		>
			<div class="p-4">
				<p v-if="versionsEqual">
					{{ $t('about.version', {version: apiVersion}) }}
				</p>
				<template v-else>
					<p>{{ $t('about.frontendVersion', {version: frontendVersion}) }}</p>
					<p>{{ $t('about.apiVersion', {version: apiVersion}) }}</p>
				</template>
				<p v-if="proActive">
					{{ $t('about.proActive') }}
				</p>
				<!-- Fork: the AGPL-3.0's Appropriate Legal Notices (section 0, 5(d)) and the source offer (section 13). -->
				<div class="about-legal">
					<i18n-t
						keypath="about.fork"
						tag="p"
						scope="global"
					>
						<template #vikunja>
							<BaseButton :href="POWERED_BY">
								Vikunja
							</BaseButton>
						</template>
					</i18n-t>
					<p>{{ $t('about.copyright') }}</p>
					<p>{{ $t('about.license') }}</p>
					<p class="about-links">
						<BaseButton :href="LICENSE_URL">
							{{ $t('about.licenseLink') }}
						</BaseButton>
						<BaseButton :href="SOURCE_URL">
							{{ $t('about.source') }}
						</BaseButton>
					</p>
				</div>
			</div>
			<template #footer>
				<XButton
					variant="secondary"
					@click.prevent.stop="goBack()"
				>
					{{ $t('misc.close') }}
				</XButton>
			</template>
		</Card>
	</Modal>
</template>

<script setup lang="ts">
import {computed} from 'vue'

import {VERSION as frontendVersion} from '@/version.json'

import BaseButton from '@/components/base/BaseButton.vue'
import {useConfigStore} from '@/stores/config'
import {useGoBack} from '@/composables/useGoBack'
import {LICENSE_URL, SOURCE_URL} from '@/branding'
import {POWERED_BY} from '@/urls'

const configStore = useConfigStore()
const goBack = useGoBack()
const apiVersion = computed(() => configStore.version)
const versionsEqual = computed(() => apiVersion.value === frontendVersion)
const proActive = computed(() => configStore.enabled_pro_features.length > 0)
</script>

<style lang="scss" scoped>
.about-legal {
	margin-block-start: 1rem;
	color: var(--text-light);
	font-size: .875rem;

	p + p {
		margin-block-start: .5rem;
	}
}

.about-links {
	display: flex;
	gap: 1rem;
}
</style>
