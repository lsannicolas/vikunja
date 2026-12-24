import {createSharedComposable, useMediaQuery} from '@vueuse/core'

// Bulma's $tablet is 769px, so "mobile" is everything up to 768px.
const BULMA_MOBILE_BREAKPOINT = 768

// Fork: a touch screen up to 1099px counts too. An unfolded iPhone Duo on its side is 867px wide and 587px high, which
// is no room for a standing side menu or a date pop-over. house.scss styles the same range (search for 1099px).
const TOUCH_BREAKPOINT = 1099

export const useIsMobile = createSharedComposable(() => useMediaQuery(
	`(max-width: ${BULMA_MOBILE_BREAKPOINT}px), (max-width: ${TOUCH_BREAKPOINT}px) and (pointer: coarse)`,
))
