import {afterEach, describe, expect, it} from 'vitest'
import {mount} from '@vue/test-utils'

import FloatSheet from './FloatSheet.vue'

afterEach(() => {
	document.body.replaceChildren()
})

describe('the float sheet', () => {
	it('leaves only itself and the toasts live, and gives the page back when it closes', async () => {
		const app = document.body.appendChild(document.createElement('div'))
		const opener = app.appendChild(document.createElement('button'))
		const banners = document.body.appendChild(Object.assign(document.createElement('div'), {className: 'bottom-banners'}))
		const toast = document.body.appendChild(Object.assign(document.createElement('div'), {className: 'global-notification'}))
		const asleep = document.body.appendChild(document.createElement('div'))
		asleep.setAttribute('inert', '')
		opener.focus()

		const w = mount(FloatSheet, {props: {label: 'Move SL-12'}, slots: {default: '<button>Inbox</button>'}, attachTo: document.body})
		const sheet = document.querySelector<HTMLElement>('.float-sheet')!
		expect(app.hasAttribute('inert')).toBe(true)
		expect(banners.hasAttribute('inert')).toBe(true)
		expect(toast.hasAttribute('inert')).toBe(false)
		expect(sheet.hasAttribute('inert')).toBe(false)
		expect(document.querySelector<HTMLElement>('.float-veil')!.hasAttribute('inert')).toBe(false)
		expect(document.activeElement).toBe(sheet)

		w.unmount()
		expect(app.hasAttribute('inert')).toBe(false)
		expect(banners.hasAttribute('inert')).toBe(false)
		expect(asleep.hasAttribute('inert')).toBe(true)
		expect(document.activeElement).toBe(opener)
	})

	it('closes on Esc wherever the focus is, but not on an Esc a question inside it took', async () => {
		const w = mount(FloatSheet, {props: {label: 'Move SL-12'}, attachTo: document.body})
		document.body.focus()
		document.dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape', bubbles: true}))
		expect(w.emitted('close')).toHaveLength(1)

		const taken = new KeyboardEvent('keydown', {key: 'Escape', bubbles: true, cancelable: true})
		taken.preventDefault()
		document.dispatchEvent(taken)
		expect(w.emitted('close')).toHaveLength(1)
		w.unmount()
	})
})
