<template>
	<!-- This is a workaround to get the sw to "see" the to-be-cached version of the offline background image -->
	<div
		class="offline"
		style="height: 0;width: 0;"
	/>
	<!-- Lies over the app and never replaces it: what was typed there has to be there when the connection is back.
		A dialog, because it has to cover open dialogs too, and because the focus returns to where it was.
		In the body, because Modal hides the whole #app below an open dialog on small screens.
		Keys stop before they reach it, see keepKeys. -->
	<Teleport to="body">
		<dialog
			ref="offlineDialog"
			class="app offline"
			aria-labelledby="offline-title"
			@cancel.prevent
			@close="coverWhileOffline"
		>
			<div class="ui-aura" />
			<div class="offline-message">
				<h1
					id="offline-title"
					class="title"
				>
					{{ $t('offline.title') }}
				</h1>
				<p>{{ $t('offline.text') }}</p>
			</div>
		</dialog>
	</Teleport>
	<template v-if="baseStore.ready">
		<slot />
	</template>
	<section v-else-if="online && baseStore.error !== ''">
		<NoAuthWrapper>
			<Message
				v-if="baseStore.error === ERROR_RATE_LIMITED"
				variant="danger"
				class="mbe-4"
			>
				{{ $t('ready.rateLimited') }}
			</Message>
			<template v-else>
				<p v-if="baseStore.error === ERROR_NO_API_URL">
					{{ $t('ready.noApiUrlConfigured') }}
				</p>
				<Message
					v-else
					variant="danger"
					class="mbe-4"
				>
					<p>
						{{ $t('ready.errorOccured') }}<br>
						{{ baseStore.error }}
					</p>
					<p>
						{{ $t('ready.checkApiUrl') }}
					</p>
				</Message>
				<ApiConfig
					:configure-open="true"
					@foundApi="baseStore.loadApp()"
				/>
			</template>
		</NoAuthWrapper>
	</section>
	<CustomTransition name="fade">
		<section
			v-if="baseStore.loading"
			class="vikunja-loading"
		>
			<Logo class="logo" />
			<p>
				<span class="loader-container is-loading-small is-loading" />
				{{ $t('ready.loading') }}
			</p>
		</section>
	</CustomTransition>
</template>

<script lang="ts" setup>
import {onMounted, useTemplateRef, watch} from 'vue'
import {useEventListener} from '@vueuse/core'

import Logo from '@/assets/logo.svg?component'
import ApiConfig from '@/components/misc/ApiConfig.vue'
import Message from '@/components/misc/Message.vue'
import CustomTransition from '@/components/misc/CustomTransition.vue'
import NoAuthWrapper from '@/components/misc/NoAuthWrapper.vue'

import {ERROR_NO_API_URL} from '@/helpers/checkAndSetApiUrl'

import {useOnline} from '@/composables/useOnline'
import {ERROR_RATE_LIMITED, useBaseStore} from '@/stores/base'

const online = useOnline()
const baseStore = useBaseStore()

const offlineDialog = useTemplateRef<HTMLDialogElement>('offlineDialog')
function coverWhileOffline() {
	const dialog = offlineDialog.value
	if (!dialog || dialog.open === !online.value) return
	if (online.value) dialog.close()
	else dialog.showModal()
}
// The shortcuts of the app listen on the document and would open things below or on top of the cover. The browser's own
// keys, like reload and copy, work as ever. Escape does nothing: a second one closes a dialog no matter what @cancel says.
function keepKeys(event: KeyboardEvent) {
	if (!offlineDialog.value?.open) return
	event.stopImmediatePropagation()
	if (event.key === 'Escape') event.preventDefault()
}
useEventListener(window, 'keydown', keepKeys, {capture: true})
onMounted(coverWhileOffline)
watch(online, coverWhileOffline)
</script>

<style lang="scss" scoped>
// stylelint-disable no-invalid-position-declaration

.vikunja-loading {
	display: flex;
	justify-content: center;
	align-items: center;
	block-size: 100vh;
	inline-size: 100vw;
	flex-direction: column;
	position: fixed;
	inset-block-start: 0;
	inset-inline-start: 0;
	inset-block-end: 0;
	inset-inline-end: 0;
	background: var(--grey-100);
	z-index: 99;
}

.logo {
	margin-block-end: 1rem;
	inline-size: 100px;
	block-size: 100px;
}

.loader-container {
	margin-inline-end: 1rem;

	&.is-loading::after {
		border-inline-start-color: var(--grey-400);
		border-block-end-color: var(--grey-400);
	}
}

.offline {
	background: url('@/assets/llama-nightscape.jpg') no-repeat center;
	background-size: cover;
	block-size: 100vh;
}

dialog.offline {
	inline-size: 100vw;
	max-inline-size: none;
	max-block-size: none;
	background-color: var(--bg);
	margin: 0;
	padding: 0;
	border: 0;
}

.offline-message {
	text-align: center;
	position: absolute;
	inline-size: 100vw;
	inset-block-end: 5vh;
	color: $white;
	padding: 0 1rem;
}

.title {
	text-align: center;
	color: $white;
	font-weight: 700 !important;
	font-size: 1.5rem;
}
</style>
