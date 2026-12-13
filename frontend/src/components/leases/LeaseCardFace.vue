<template>
	<div class="lease-face">
		<h3 class="lease-face__title">
			{{ item.title }}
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
				v-if="item.sweep || prs"
				class="lease-face__meta"
			>
				<span
					v-if="item.sweep"
					class="lease-tag"
					:class="{'is-accent': held}"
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
			<div
				v-if="item.state === 'review'"
				class="lease-face__meta"
			>
				stack merged · watching deploy
			</div>
			<div
				v-if="item.state === 'released' || item.state === 'lapsed'"
				class="lease-face__meta"
			>
				<span
					class="lease-tag"
					:class="{'is-ok': item.state === 'released'}"
				>{{ item.state }}</span>
			</div>
		</template>
		<div
			v-else-if="behind.length"
			class="lease-face__meta"
		>
			<span class="lease-tag is-warn">behind: {{ behind[0].sweep ? `sweep/${behind[0].sweep}` : behind[0].title }}</span>
		</div>

		<div class="lease-face__who">
			<span
				v-if="held || isWaiter(item)"
				class="lease-mark"
				aria-hidden="true"
			>{{ holderMark(item.holder) }}</span>
			<span>{{ whoLine }}</span>
		</div>
	</div>
</template>

<script setup lang="ts">
import {computed} from 'vue'

import type {Lease, LeaseBoard, LeaseWaiter} from '@/client/queries/leases'
import {useGlobalNow} from '@/composables/useGlobalNow'
import {blockers, clock, duration, holderMark, isWaiter, prsText} from './leaseText'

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
const behind = computed(() => isWaiter(props.item) ? blockers(props.item, props.board) : [])

const whoLine = computed(() => {
	const it = props.item
	if (isWaiter(it)) return `${it.holder} · parked ${duration(it.created_at, now.value)}`
	if (it.state === 'review') return `${it.holder} · held until ${clock(it.expires_at)} or released`
	if (it.state === 'active') return `${it.holder} · ends ${clock(it.expires_at)}`
	const held = duration(it.created_at, it.ended_at ? new Date(it.ended_at) : now.value)
	return it.state === 'lapsed' ? `agent stopped · freed after ${held}` : `held ${held}${prs.value ? ` · ${prs.value}` : ''}`
})
</script>

<style lang="scss" scoped src="./lease.scss" />
