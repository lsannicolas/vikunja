<template>
	<Teleport to="body">
		<!-- Fork: the house sheet (ui-kit DESIGN.md, Screens). Its veil and the sheet lie over the bars (the kit's layers:
		tab bar 20, veil 30, sheet 31; Vikunja's top bar is 30 and earlier in the page), the page behind is inert while it is
		open, and focus goes back to where it came from. -->
		<div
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
			@keydown.esc="emit('close')"
		>
			<slot />
		</aside>
	</Teleport>
</template>

<script setup lang="ts">
import {onBeforeUnmount, onMounted, useTemplateRef} from 'vue'

const props = defineProps<{
	label: string
	// Where focus goes on close when the sheet was opened by something that cannot hold it (a click on a card).
	returnTo?: HTMLElement | null
}>()

const emit = defineEmits<{close: []}>()

const sheet = useTemplateRef<HTMLElement>('sheet')
let opener: HTMLElement | null = null

onMounted(() => {
	const active = document.activeElement
	opener = active instanceof HTMLElement && active !== document.body ? active : null
	document.getElementById('app')?.setAttribute('inert', '')
	sheet.value?.focus()
})

onBeforeUnmount(() => {
	document.getElementById('app')?.removeAttribute('inert')
	const target = opener?.isConnected ? opener : props.returnTo?.querySelector<HTMLElement>('a[href], button')
	target?.focus()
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
