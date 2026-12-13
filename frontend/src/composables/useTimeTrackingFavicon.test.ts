import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {effectScope, nextTick, type EffectScope} from 'vue'

import {useTimeTrackingFavicon} from './useTimeTrackingFavicon'

const {hasActiveTimer} = await vi.hoisted(async () => {
	const {ref} = await import('vue')
	return {hasActiveTimer: ref(false)}
})

vi.mock('@/composables/useTimeTracking', () => ({
	useTimeTracking: () => ({hasActiveTimer}),
}))

// index.html's two icon links: the ICO, and the SVG that browsers prefer.
function iconHrefs() {
	return [...document.querySelectorAll('link[rel="icon"]')].map(link => link.getAttribute('href'))
}

describe('useTimeTrackingFavicon', () => {
	let scope: EffectScope

	beforeEach(() => {
		hasActiveTimer.value = false
		document.head.innerHTML = `
			<link rel="icon" href="/favicon.ico" sizes="32x32">
			<link rel="icon" href="/images/icons/favicon.svg" type="image/svg+xml">`
		scope = effectScope()
		scope.run(() => useTimeTrackingFavicon())
	})

	afterEach(() => {
		scope.stop()
		document.head.innerHTML = ''
	})

	it('keeps the normal icons while no timer runs', () => {
		expect(iconHrefs()).toEqual(['/favicon.ico', '/images/icons/favicon.svg'])
	})

	it('swaps each icon link to its own tracking twin, and back', async () => {
		hasActiveTimer.value = true
		await nextTick()
		expect(iconHrefs()).toEqual([
			'/images/icons/favicon-tracking-32x32.png',
			'/images/icons/favicon-tracking.svg',
		])

		hasActiveTimer.value = false
		await nextTick()
		expect(iconHrefs()).toEqual(['/favicon.ico', '/images/icons/favicon.svg'])
	})
})
