import {expect, it, vi} from 'vitest'
import {mount} from '@vue/test-utils'

vi.mock('@/composables/useLabelStyles', () => ({useLabelStyles: () => ({getLabelStyles: () => ({})})}))

import Label from './Label.vue'

it.each([['repo:nexus', 'nexus'], ['repo:', 'repo:'], ['my repo:x', 'my repo:x'], ['Home', 'Home']])('shows %s as %s', (title, shown) => {
	expect(mount(Label, {props: {label: {id: 1, title}}}).text()).toBe(shown)
})
