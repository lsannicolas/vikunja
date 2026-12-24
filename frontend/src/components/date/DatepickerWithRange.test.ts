import {describe, it, expect, beforeEach} from 'vitest'
import {mount} from '@vue/test-utils'
import {setActivePinia, createPinia} from 'pinia'
import {createI18n} from 'vue-i18n'
import DatepickerWithRange from './DatepickerWithRange.vue'
import en from '@/i18n/lang/en.json'

const i18n = createI18n({legacy: false, locale: 'en', messages: {en}})

function mountPicker() {
    return mount(DatepickerWithRange, {
        props: {modelValue: {dateFrom: '', dateTo: ''}},
        global: {
            plugins: [i18n],
            stubs: ['RouterLink', 'Modal', 'XButton', 'BaseButton', 'Popup', 'flat-pickr'],
        },
    })
}

describe('DatepickerWithRange predefined ranges', () => {
    beforeEach(() => {
        setActivePinia(createPinia())
    })
    it('selects Last Week range', async () => {
        const wrapper = mountPicker()
        ;(wrapper.vm as any).setDateRange(['now/w-1w', 'now/w'])
        await wrapper.vm.$nextTick()
        const last = wrapper.emitted('update:modelValue')?.pop()?.[0]
        expect(last).toEqual({dateFrom: 'now/w-1w', dateTo: 'now/w'})
    })

    it('selects Last Month range', async () => {
        const wrapper = mountPicker()
        ;(wrapper.vm as any).setDateRange(['now/M-1M', 'now/M'])
        await wrapper.vm.$nextTick()
        const last = wrapper.emitted('update:modelValue')?.pop()?.[0]
        expect(last).toEqual({dateFrom: 'now/M-1M', dateTo: 'now/M'})
    })

    // A cleared range (the Custom option) comes back as null via v-model; the
    // modelValue watcher must coerce it, not call null.toISOString().
    it('accepts a null modelValue without crashing', async () => {
        const wrapper = mountPicker()
        await wrapper.setProps({modelValue: {dateFrom: 'now/w', dateTo: 'now/w+1w'}})
        await wrapper.vm.$nextTick()
        expect((wrapper.vm as any).from).toBe('now/w')

        await wrapper.setProps({modelValue: {dateFrom: null, dateTo: null}})
        await wrapper.vm.$nextTick()
        expect((wrapper.vm as any).from).toBe('')
        expect((wrapper.vm as any).to).toBe('')
    })

    describe('with a stored moment', () => {
        const from = new Date(2026, 11, 24, 5, 50, 20).toISOString()
        const to = new Date(2026, 11, 31, 5, 50, 20).toISOString()

        function mountWith(dateFrom: Date | string, dateTo: Date | string) {
            const wrapper = mount(DatepickerWithRange, {
                props: {modelValue: {dateFrom, dateTo}},
                global: {
                    plugins: [i18n],
                    stubs: {CalendarMonth: true, DatepickerShell: {template: '<div><slot /></div>'}},
                },
            })
            return {wrapper, inputs: wrapper.findAll('input')}
        }

        it('shows a date and time and leaves the range alone', () => {
            const {wrapper, inputs} = mountWith(from, new Date(to))
            expect(inputs.map(i => i.element.value)).toEqual(['2026-12-24 05:50', '2026-12-31 05:50'])
            expect(wrapper.emitted('update:modelValue')).toBeUndefined()
        })

        it('keeps the exact moment of the side that is not edited', async () => {
            const {wrapper, inputs} = mountWith(from, to)
            await inputs[1].setValue('2027-01-02')
            expect(wrapper.emitted('update:modelValue')?.pop()).toEqual([{dateFrom: from, dateTo: '2027-01-02'}])
        })

        it('shows datemath and text it cannot read as they are', () => {
            const {inputs} = mountWith('2026-12-24T05:50:20Z||+1d', '2026-12-99T05:50:20Z')
            expect(inputs.map(i => i.element.value)).toEqual(['2026-12-24T05:50:20Z||+1d', '2026-12-99T05:50:20Z'])
        })
    })
})
