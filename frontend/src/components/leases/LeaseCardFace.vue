<template>
	<div class="lease-face">
		<h3 class="lease-face__title">
			<!-- The click reaches the card, which opens the lease sheet; a button so the keyboard can open it too. -->
			<button
				type="button"
				class="lease-face__open"
			>
				{{ item.title }}
			</button>
		</h3>

		<div class="lease-face__meta">
			<span
				v-for="repo in shownRepos"
				:key="repo"
				class="lease-tag is-repo"
			>{{ repo }}</span>
			<span
				v-if="moreRepos > 0"
				class="lease-tag"
			>+{{ moreRepos }}</span>
		</div>

		<template v-if="!isWaiter(item)">
			<div
				v-if="item.sweep || (prs && item.state !== 'released')"
				class="lease-face__meta"
			>
				<span
					v-if="item.sweep"
					class="lease-tag"
				>sweep/{{ item.sweep }}</span>
				<span v-if="prs && item.state !== 'released'">{{ prs }}</span>
			</div>
			<div
				v-if="held && item.prs_total > 0"
				class="lease-meter"
				role="meter"
				:aria-valuenow="item.prs_done"
				aria-valuemin="0"
				:aria-valuemax="item.prs_total"
				:aria-label="prs"
			>
				<i :style="{inlineSize: `${Math.min(100, 100 * item.prs_done / item.prs_total)}%`}" />
			</div>
			<p
				v-if="item.state === 'review'"
				class="lease-face__meta"
			>
				Stack merged, watching the deploy
			</p>
		</template>
		<p
			v-else-if="behind"
			class="lease-face__meta"
		>
			Waits on {{ behind }}
		</p>

		<p
			v-if="held || isWaiter(item)"
			class="lease-face__who"
		>
			<span
				class="lease-mark"
				aria-hidden="true"
			>{{ who.mark }}</span>
			<span class="lease-face__name"><span class="is-sr-only">{{ who.machine }}, </span>{{ who.name }}</span>
			<span
				v-if="time"
				class="lease-face__when"
				:class="{'is-late': time.late}"
			>
				<Icon
					v-if="time.late"
					icon="exclamation-circle"
				/>
				{{ time.words }}&nbsp;<time :datetime="time.at">{{ clock(time.at) }}</time>
			</span>
			<span
				v-else-if="item.state === 'ready_to_wake'"
				class="lease-face__when"
			>free, agent not told yet</span>
			<span
				v-else
				class="lease-face__when"
			>parked {{ duration(item.created_at, now) }}</span>
		</p>
		<p
			v-else-if="!isWaiter(item) && item.state === 'lapsed'"
			class="lease-face__note is-late"
		>
			<Icon icon="exclamation-circle" />
			Lapsed {{ item.ended_at ? when(item.ended_at, now) : '' }}: the agent stopped renewing after {{ heldFor }}
		</p>
		<p
			v-else-if="!isWaiter(item)"
			class="lease-face__note"
		>
			Released after {{ heldFor }}
		</p>
	</div>
</template>

<script setup lang="ts">
import {computed} from 'vue'

import type {Lease, LeaseBoard, LeaseWaiter} from '@/client/queries/leases'
import {useGlobalNow} from '@/composables/useGlobalNow'
import {claimTime, clock, duration, holderParts, isWaiter, prsText, waitsOn, when} from './leaseText'

const props = defineProps<{
	item: Lease | LeaseWaiter
	board: LeaseBoard | undefined
}>()

const MAX_REPOS = 3
const {now} = useGlobalNow()

const shownRepos = computed(() => props.item.repos.slice(0, MAX_REPOS))
const moreRepos = computed(() => props.item.repos.length - MAX_REPOS)
const held = computed(() => !isWaiter(props.item) && (props.item.state === 'active' || props.item.state === 'review'))
const prs = computed(() => isWaiter(props.item) ? '' : prsText(props.item))
const behind = computed(() => isWaiter(props.item) ? waitsOn(props.item, props.board) : '')
const who = computed(() => holderParts(props.item.holder))
const time = computed(() => !isWaiter(props.item) && held.value ? claimTime(props.item, now.value) : undefined)
const heldFor = computed(() => isWaiter(props.item)
	? ''
	: duration(props.item.created_at, props.item.ended_at ? new Date(props.item.ended_at) : now.value))
</script>

<style lang="scss" scoped src="./lease.scss" />
