import {ref} from 'vue'
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {enableAutoUnmount, mount} from '@vue/test-utils'

const online = vi.hoisted(() => ({value: null as unknown as {value: boolean}}))
vi.mock('@/composables/useOnline', () => ({useOnline: () => online.value}))
vi.mock('@/stores/base', () => ({
	ERROR_RATE_LIMITED: 'rate-limited',
	useBaseStore: () => ({ready: true, loading: false, error: ''}),
}))

import Ready from './Ready.vue'

enableAutoUnmount(afterEach)

function mountReady() {
	return mount(Ready, {
		attachTo: document.body,
		slots: {default: '<textarea />'},
		global: {
			mocks: {$t: (key: string) => key},
			stubs: {ApiConfig: true, NoAuthWrapper: true, CustomTransition: true, Logo: true},
		},
	})
}

const cover = () => document.querySelector('dialog') as HTMLDialogElement

describe('Ready while offline', () => {
	beforeEach(() => {
		online.value = ref(true)
	})

	it('covers the app and leaves everything typed in it alone', async () => {
		const wrapper = mountReady()
		const box = wrapper.get('textarea')
		const dialog = cover()
		box.element.value = 'half a tas'
		expect(dialog.open).toBe(false)
		expect(dialog.parentElement).toBe(document.body)

		online.value.value = false
		await wrapper.vm.$nextTick()
		expect(dialog.open).toBe(true)
		expect(dialog.textContent).toContain('offline.title')

		online.value.value = true
		await wrapper.vm.$nextTick()
		expect(dialog.open).toBe(false)
		expect(wrapper.get('textarea').element).toBe(box.element)
		expect(box.element.value).toBe('half a tas')
	})

	it('lets no key reach the page behind it, and leaves the keys of the browser alone', async () => {
		const wrapper = mountReady()
		const shortcut = vi.fn()
		document.addEventListener('keydown', shortcut)
		const press = (key: string, target: Element = document.body) => {
			const event = new KeyboardEvent('keydown', {key, bubbles: true, cancelable: true})
			target.dispatchEvent(event)
			return event
		}

		press('k')
		expect(shortcut).toHaveBeenCalledOnce()

		online.value.value = false
		await wrapper.vm.$nextTick()
		expect(press('k').defaultPrevented).toBe(false)
		press('k', cover())
		expect(press('Escape', cover()).defaultPrevented).toBe(true)
		expect(shortcut).toHaveBeenCalledOnce()

		online.value.value = true
		await wrapper.vm.$nextTick()
		press('k')
		expect(shortcut).toHaveBeenCalledTimes(2)
		document.removeEventListener('keydown', shortcut)
	})

	it('says so from the start, and Escape does not take it away', async () => {
		online.value.value = false
		mountReady()
		const dialog = cover()
		expect(dialog.open).toBe(true)

		dialog.close()
		dialog.dispatchEvent(new Event('close'))
		expect(dialog.open).toBe(true)
	})
})
