<template>
	<Teleport to="body">
		<!-- Fork: the house sheet (ui-kit DESIGN.md, Screens). Its veil and the sheet lie over the bars (the kit's layers:
		tab bar 20, veil 30, sheet 31; Vikunja's top bar is 30 and earlier in the page), everything else on the page is
		inert while it is open, and focus goes back to where it came from. -->
		<div
			ref="veil"
			class="float-veil ui-fade"
			@click="emit('close')"
		/>
		<aside
			ref="sheet"
			class="float-sheet ui-rise-in"
			role="dialog"
			aria-modal="true"
			:aria-label="label"
			tabindex="-1"
		>
			<slot />
		</aside>
	</Teleport>
</template>

<script setup lang="ts">
import {onBeforeUnmount, onMounted, useTemplateRef} from 'vue'
import {useEventListener} from '@vueuse/core'

import {cardBeside, focusCard} from './leaseText'

const props = defineProps<{
	label: string
	// The card the sheet belongs to (an element with its data-task-id).
	returnTo?: HTMLElement | null
}>()

const emit = defineEmits<{close: []}>()

const veil = useTemplateRef<HTMLElement>('veil')
const sheet = useTemplateRef<HTMLElement>('sheet')
let opener: HTMLElement | null = null
let beside: number | undefined
let madeInert: Element[] = []

// Esc closes the sheet wherever focus is, even after a busy button let it go. A question inside it takes Esc first.
useEventListener(document, 'keydown', (e: KeyboardEvent) => {
	if (e.key === 'Escape' && !e.defaultPrevented) emit('close')
})

onMounted(() => {
	const active = document.activeElement
	opener = active instanceof HTMLElement && active !== document.body ? active : null
	beside = cardBeside(Number(props.returnTo?.dataset.taskId))
	// The page and what Vikunja puts beside it in the body (the bottom banners, z 5000) take no tap or focus while the
	// sheet is open. Toasts stay live, so a screen reader still hears them.
	madeInert = [...document.body.children].filter(el => el !== veil.value && el !== sheet.value
		&& !el.classList.contains('global-notification') && !el.hasAttribute('inert'))
	madeInert.forEach(el => el.setAttribute('inert', ''))
	sheet.value?.focus()
})

// A sheet that belongs to a card gives focus back to the card, found anew in case it changed column; any other sheet
// to what opened it.
onBeforeUnmount(() => {
	madeInert.forEach(el => el.removeAttribute('inert'))
	const taskId = Number(props.returnTo?.dataset.taskId)
	if (taskId) focusCard(taskId, beside)
	else if (opener?.isConnected) opener.focus()
})
</script>

<style lang="scss" scoped>
.float-veil {
	position: fixed;
	inset: 0;
	z-index: 30;
	background: color-mix(in srgb, var(--bg) 40%, transparent);
}

// The one glass surface on its screen: dense glass, a sheet's corner. On a desktop it stands at the right edge from
// the top of the pane down, clear of the top bar; on a phone it rises from the foot. Either way it keeps clear of the
// system's insets.
.float-sheet {
	position: fixed;
	z-index: 31;
	inset-block: max(#{$navbar-height} + 12px, env(safe-area-inset-top) + 12px) auto;
	inset-inline-end: max(16px, env(safe-area-inset-right));
	inline-size: min(400px, calc(100vw - 32px));
	max-block-size: calc(100dvh - #{$navbar-height} - 28px);
	overflow-y: auto;
	display: flex;
	flex-direction: column;
	gap: 14px;
	padding: 20px;
	border-radius: var(--r-xl);
	background: var(--glass-dense);
	backdrop-filter: var(--glass-filter);
	box-shadow: var(--glass-shadow);
	color: var(--fg);
	outline: none;

	@media (width <= 599px) {
		inset-block: auto max(8px, env(safe-area-inset-bottom));
		inset-inline: max(8px, env(safe-area-inset-left)) max(8px, env(safe-area-inset-right));
		inline-size: auto;
		max-block-size: calc(100dvh - 48px);
	}
}
</style>

<style lang="scss">
// Vikunja's bottom banners (the add-to-home-screen prompt, z 5000) would lie over the sheet's foot on a phone, so they
// wait until it closes.
body:has(> .float-sheet) .bottom-banners {
	visibility: hidden;
}
</style>
