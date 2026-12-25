import {beforeEach, describe, expect, it, vi} from 'vitest'
import {flushPromises, shallowMount} from '@vue/test-utils'
import {createPinia} from 'pinia'
import {QueryClient, VueQueryPlugin} from '@tanstack/vue-query'
import type {Label} from '@/client/generated'

const sdk = vi.hoisted(() => ({taskLabelsCreate: vi.fn()}))
vi.mock('@/client/generated', () => sdk)
vi.mock('@/message', () => ({error: vi.fn(), success: vi.fn()}))
const available = vi.hoisted(() => [{id: 1, title: 'First'}, {id: 2, title: 'Second'}])
vi.mock('@/composables/useLabels', () => ({
	useLabels: () => ({
		isPending: {value: false},
		filterLabelsByQuery: (hidden: Label[]) => available.filter(({id}) => !hidden.some(label => label.id === id)),
	}),
}))
vi.mock('vue-i18n', async importOriginal => ({
	...await importOriginal<typeof import('vue-i18n')>(),
	useI18n: () => ({t: (key: string) => key}),
}))

import EditLabels from './EditLabels.vue'

describe('EditLabels', () => {
	beforeEach(() => {
		sdk.taskLabelsCreate.mockReset()
	})

	it('takes a label back off that could not be saved and offers it again', async () => {
		sdk.taskLabelsCreate.mockRejectedValue(new Error('Failed to fetch'))
		const errors: unknown[] = []
		const wrapper = shallowMount(EditLabels, {
			props: {modelValue: [available[0]], taskId: 5},
			global: {
				plugins: [createPinia(), [VueQueryPlugin, {queryClient: new QueryClient()}]],
				mocks: {$t: (key: string) => key},
				directives: {cy: () => {}},
				config: {errorHandler: cause => errors.push(cause)},
			},
		})
		const picker = wrapper.findComponent({name: 'Multiselect'})

		// The picker shows the label first and then reports the choice.
		picker.vm.$emit('update:modelValue', [...available])
		picker.vm.$emit('select', available[1])
		await flushPromises()

		expect(errors).toHaveLength(1)
		expect(picker.props('modelValue')).toEqual([available[0]])
		expect(picker.props('searchResults')).toEqual([available[1]])
	})
})
