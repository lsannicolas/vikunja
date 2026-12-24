import {describe, it, expect} from 'vitest'
import {mount} from '@vue/test-utils'
import {createI18n} from 'vue-i18n'

import GanttRowBars from './GanttRowBars.vue'
import en from '@/i18n/lang/en.json'
import type {GanttBarDateType} from '@/composables/useGanttBar'

const i18n = createI18n({legacy: false, locale: 'en', messages: {en}})

// Eight days of 30 px each: a bar 240 px wide.
function mountBar(dateType: GanttBarDateType, label: string) {
	const tooltips: unknown[] = []
	const wrapper = mount(GanttRowBars, {
		props: {
			bars: [{id: '1', start: new Date(2026, 11, 1), end: new Date(2026, 11, 9), meta: {label, dateType}}],
			totalWidth: 900,
			dateFromDate: new Date(2026, 11, 1),
			dateToDate: new Date(2026, 11, 30),
			dayWidthPixels: 30,
			isDragging: false,
			isResizing: false,
			dragState: null,
			focusedRow: null,
			focusedCell: null,
			rowId: 'row-1',
			isParent: false,
			isCollapsed: false,
		},
		global: {
			plugins: [i18n],
			directives: {tooltip: (_, {value}) => tooltips.push(value)},
		},
	})
	const bar = wrapper.find('rect.gantt-bar')
	return {tooltip: tooltips.at(-1), barWidth: Number(bar.attributes('width')), textX: Number(wrapper.find('text').attributes('x'))}
}

describe('GanttRowBars.vue', () => {
	it('starts the name of a bar with only an end where the bar is solid', () => {
		const {barWidth, textX} = mountBar('endOnly', 'Short')
		expect(barWidth).toBe(240)
		expect(textX).toBe(36)
	})

	// Without a canvas a letter counts as 8 px, so 26 letters are 208 px: enough room on a full bar, not on a faded one.
	it('offers the full name as a tooltip only when the bar cuts it off', () => {
		const label = 'x'.repeat(26)
		expect(mountBar('both', label).tooltip).toBeUndefined()
		expect(mountBar('endOnly', label).tooltip).toBe(label)
	})
})
