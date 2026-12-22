<template>
	<section class="sessions">
		<div class="lease-actions">
			<h1
				class="lease-face__title"
				tabindex="-1"
			>
				{{ ended ? 'Ended' : 'Active' }}
			</h1>
			<button
				class="lease-btn"
				type="button"
				@click="ended = !ended"
			>
				{{ ended ? 'Show active' : 'Show ended' }}
			</button>
		</div>
		<p
			v-if="isPending"
			role="status"
		>
			Loading sessions…
		</p>
		<div
			v-else-if="isError"
			class="lease-alert"
			role="alert"
		>
			Could not load sessions.
			<button
				class="lease-btn"
				type="button"
				@click="refetch()"
			>
				Try again
			</button>
		</div>
		<p
			v-else-if="!sessions?.length"
			role="status"
		>
			{{ ended ? 'No ended sessions.' : 'No active sessions.' }}
		</p>
		<SessionCard
			v-for="session in sessions"
			:key="session.id"
			:session="session"
			:overlap="overlaps.has(session.id)"
		/>
	</section>
</template>

<script setup lang="ts">
import {computed, ref} from 'vue'
import {useI18n} from 'vue-i18n'

import {useAgentSessions} from '@/client/queries/sessions'
import SessionCard from '@/components/sessions/SessionCard.vue'
import {overlappingIds} from '@/components/sessions/sessionText'
import {useTitle} from '@/composables/useTitle'

const {t} = useI18n()
useTitle(() => t('navigation.sessions'))

const ended = ref(false)
const {data: sessions, isPending, isError, refetch} = useAgentSessions(ended)
const overlaps = computed(() => overlappingIds(sessions.value ?? []))
</script>

<style lang="scss" scoped src="../../components/leases/lease.scss" />

<style lang="scss" scoped>
.sessions {
	display: flex;
	flex-direction: column;
	gap: 12px;
	max-inline-size: 48rem;
	margin-inline: auto;
	padding-block: 12px;
}

.sessions .lease-btn {
	min-block-size: 44px;
}

.lease-actions {
	align-items: center;
	justify-content: space-between;
}
</style>
