import {watch} from 'vue'
import {createSharedComposable, tryOnMounted} from '@vueuse/core'

import {useTimeTracking} from '@/composables/useTimeTracking'
import {getFullBaseUrl} from '@/helpers/getFullBaseUrl'

const TRACKING_FAVICON = `${getFullBaseUrl()}images/icons/favicon-tracking-32x32.png`
const TRACKING_FAVICON_SVG = `${getFullBaseUrl()}images/icons/favicon-tracking.svg`

// Swaps in a favicon with a small red dot in the lower right corner while a timer
// is running, so an active time tracking session is visible even when the tab
// isn't focused. Fork: index.html has an SVG icon link beside the ICO one, and
// browsers show the SVG, so each link swaps to its own tracking twin.
export const useTimeTrackingFavicon = createSharedComposable(() => {
	const {hasActiveTimer} = useTimeTracking()

	const links = [...document.querySelectorAll<HTMLLinkElement>('link[rel="icon"]')].map(link => ({
		link,
		href: link.getAttribute('href') ?? '/favicon.ico',
	}))

	function update(active: boolean) {
		for (const {link, href} of links) {
			const tracking = link.type === 'image/svg+xml' ? TRACKING_FAVICON_SVG : TRACKING_FAVICON
			link.href = active ? tracking : href
		}
	}

	watch(hasActiveTimer, update, {flush: 'post'})
	tryOnMounted(() => update(hasActiveTimer.value))
})
