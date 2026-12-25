import {describe, it, expect, beforeEach} from 'vitest'
import {defineComponent, h, ref} from 'vue'
import {mount, flushPromises, type VueWrapper} from '@vue/test-utils'
import {createI18n} from 'vue-i18n'
import type {Editor} from '@tiptap/core'

import TipTap from './TipTap.vue'
import en from '@/i18n/lang/en.json'

const i18n = createI18n({legacy: false, locale: 'en', messages: {en}})

function mountWithDraft(draft: string, saved = '', showSave = false) {
	localStorage.setItem('editorDraft-task-comment-1', draft)
	const text = ref(saved)
	const Parent = defineComponent({
		setup: () => () => h(TipTap, {
			modelValue: text.value,
			'onUpdate:modelValue': (v: string) => { text.value = v },
			storageKey: 'task-comment-1',
			showSave,
		}),
	})
	return mount(Parent, {
		global: {
			plugins: [i18n],
			stubs: {XButton: {template: '<button><slot/></button>'}},
		},
		attachTo: document.body,
	})
}

describe('TipTap draft restore', () => {
	beforeEach(() => localStorage.clear())

	it.each([
		'<p>hello</p>',
		'<p>hello  world</p>',
		'<p>hello</p><p></p>',
		'<p>a</p><ul><li><p>b</p></li></ul>',
	])('stays in edit mode for %s', async draft => {
		const wrapper = mountWithDraft(draft)
		await flushPromises()
		await flushPromises()
		expect(wrapper.find('.tiptap__editor-is-edit-enabled').exists()).toBe(true)
	})

	it('drops the grid of a table whose spans imply too many cells', async () => {
		const wrapper = mountWithDraft('<table><tr><td colspan="100000000">x</td></tr></table>')
		await flushPromises()

		expect(wrapper.find('table').exists()).toBe(false)
		expect(wrapper.text()).toContain('x')
	})

	const button = (wrapper: VueWrapper, text: string) => wrapper.findAll('button').find(b => b.text() === text)!

	it('keeps the draft when saving, since the save can still fail', async () => {
		const wrapper = mountWithDraft('', '', true)
		await flushPromises()
		const {editor} = wrapper.get('.ProseMirror').element as HTMLElement & {editor: Editor}
		editor.commands.setContent('<p>hello</p>', {emitUpdate: true})
		await flushPromises()

		await button(wrapper, 'Save').trigger('click')

		expect(wrapper.findComponent(TipTap).emitted('save')).toEqual([['<p>hello</p>']])
		expect(localStorage.getItem('editorDraft-task-comment-1')).toBe('<p>hello</p>')
	})

	it('offers a draft that differs from the saved text without replacing it', async () => {
		const wrapper = mountWithDraft('<p>typed</p>', '<p>saved</p>')
		await flushPromises()
		expect(wrapper.get('.tiptap__editor').text()).toBe('saved')

		await button(wrapper, 'Bring it back').trigger('click')

		expect(wrapper.get('.tiptap__editor').text()).toBe('typed')
		expect(wrapper.find('.tiptap__unsaved').exists()).toBe(false)
	})

	it('throws an offered draft away', async () => {
		const wrapper = mountWithDraft('<p>typed</p>', '<p>saved</p>')
		await flushPromises()

		await button(wrapper, 'Throw it away').trigger('click')

		expect(localStorage.getItem('editorDraft-task-comment-1')).toBeNull()
		expect(wrapper.get('.tiptap__editor').text()).toBe('saved')
	})

	it('offers nothing when the draft is the saved text', async () => {
		const wrapper = mountWithDraft('<p>saved</p>', '<p>saved</p>')
		await flushPromises()
		expect(wrapper.find('.tiptap__unsaved').exists()).toBe(false)
	})
})
