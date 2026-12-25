import {describe, it, expect, beforeEach} from 'vitest'
import {defineComponent, h, ref} from 'vue'
import {mount, flushPromises, type VueWrapper} from '@vue/test-utils'
import {createI18n} from 'vue-i18n'
import type {Editor} from '@tiptap/core'

import TipTap from './TipTap.vue'
import en from '@/i18n/lang/en.json'

const i18n = createI18n({legacy: false, locale: 'en', messages: {en}})

function mountWithDraft(draft: string, saved = '', attrs: Record<string, unknown> = {}) {
	localStorage.setItem('editorDraft-task-comment-1', draft)
	const text = ref(saved)
	const Parent = defineComponent({
		setup: () => () => h(TipTap, {
			modelValue: text.value,
			'onUpdate:modelValue': (v: string) => { text.value = v },
			storageKey: 'task-comment-1',
			...attrs,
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

// Opening the whole editor takes seconds on a busy machine.
describe('TipTap draft restore', {timeout: 20_000}, () => {
	beforeEach(() => localStorage.clear())

	it.each([
		'<p>hello</p>',
		'<p>hello  world</p>',
		'<p>hello</p><p></p>',
		'<p>a</p><ul><li><p>b</p></li></ul>',
	])('stays in edit mode for %s', async draft => {
		const wrapper = mountWithDraft(draft, '', {fillFromDraft: true})
		await flushPromises()
		await flushPromises()
		expect(wrapper.find('.tiptap__editor-is-edit-enabled').exists()).toBe(true)
	})

	it('drops the grid of a table whose spans imply too many cells', async () => {
		const wrapper = mountWithDraft('<table><tr><td colspan="100000000">x</td></tr></table>', '', {fillFromDraft: true})
		await flushPromises()

		expect(wrapper.find('table').exists()).toBe(false)
		expect(wrapper.text()).toContain('x')
	})

	async function type(wrapper: VueWrapper, text: string) {
		const {editor} = wrapper.get('.ProseMirror').element as HTMLElement & {editor: Editor}
		editor.commands.setContent(text, {emitUpdate: true})
		await flushPromises()
	}

	const button = (wrapper: VueWrapper, text: string) => wrapper.findAll('button').find(b => b.text() === text)!

	it('keeps the draft when saving, since the save can still fail', async () => {
		const wrapper = mountWithDraft('', '', {showSave: true})
		await flushPromises()
		await type(wrapper, '<p>hello</p>')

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

	it('offers a draft for an empty text too', async () => {
		const wrapper = mountWithDraft('<p>typed</p>')
		await flushPromises()
		expect(wrapper.get('.tiptap__editor').text()).toBe('')
		expect(wrapper.findComponent(TipTap).props('modelValue')).toBe('')

		await button(wrapper, 'Bring it back').trigger('click')

		expect(wrapper.findComponent(TipTap).props('modelValue')).toBe('<p>typed</p>')
	})

	it('brings a draft back below what was typed since', async () => {
		const wrapper = mountWithDraft('<p>typed</p>', '<p>saved</p>')
		await flushPromises()
		await type(wrapper, '<p>saved and new</p>')

		await button(wrapper, 'Bring it back').trigger('click')

		expect(wrapper.findComponent(TipTap).props('modelValue')).toBe('<p>saved and new</p><p>typed</p>')
		expect(localStorage.getItem('editorDraft-task-comment-1')).toBe('<p>saved and new</p><p>typed</p>')
	})

	it('goes back to the stored text on Escape and still offers the older draft', async () => {
		const wrapper: VueWrapper = mountWithDraft('<p>typed</p>', '<p>saved</p>', {
			enableDiscardShortcut: true,
			onDiscard: () => wrapper.findComponent(TipTap).vm.$emit('update:modelValue', '<p>saved</p>'),
		})
		await flushPromises()
		await button(wrapper, 'Edit').trigger('click')
		await type(wrapper, '<p>thrown away</p>')

		await wrapper.get('.ProseMirror').trigger('keydown', {key: 'Escape'})
		await flushPromises()

		expect(wrapper.get('.tiptap__editor').text()).toBe('saved')
		expect(wrapper.find('.tiptap__editor-is-edit-enabled').exists()).toBe(false)
		expect(wrapper.findComponent(TipTap).props('modelValue')).toBe('<p>saved</p>')
		expect(localStorage.getItem('editorDraft-task-comment-1')).toBe('<p>typed</p>')
		expect(wrapper.find('.tiptap__unsaved').exists()).toBe(true)
	})

	it.each([
		['typed on', '<p>typed and more</p>', false],
		['typed on in the middle', '<p>typed</p><p>new</p><p>twice and more</p>', false],
		['replaced', '<p>something else</p>', true],
	])('offers after an Escape that threw nothing away only what is gone: %s', async (_how, text, isOffered) => {
		// The parent keeps the text, as the task description does while it shows two texts.
		const draft = text.includes('twice') ? '<p>typed</p><p>twice</p>' : '<p>typed</p>'
		const wrapper = mountWithDraft(draft, draft, {enableDiscardShortcut: true})
		await flushPromises()
		await button(wrapper, 'Edit').trigger('click')
		await type(wrapper, text)

		await wrapper.get('.ProseMirror').trigger('keydown', {key: 'Escape'})
		await flushPromises()

		expect(wrapper.findComponent(TipTap).props('modelValue')).toBe(text)
		expect(wrapper.find('.tiptap__unsaved').exists()).toBe(isOffered)
	})

	it('goes on offering what was offered before an Escape that threw nothing away', async () => {
		// All its words are in the saved text, but it was never brought back.
		const wrapper = mountWithDraft('<p>one</p>', '<p>one two</p>', {enableDiscardShortcut: true})
		await flushPromises()
		await button(wrapper, 'Edit').trigger('click')
		await wrapper.get('.ProseMirror').trigger('keydown', {key: 'Escape'})
		await flushPromises()

		expect(wrapper.find('.tiptap__unsaved').exists()).toBe(true)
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
