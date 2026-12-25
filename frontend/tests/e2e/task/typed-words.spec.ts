import type {APIRequestContext, Locator, Page} from '@playwright/test'

import {test, expect} from '../../support/fixtures'
import {TaskFactory} from '../../factories/task'
import {createProjects} from '../project/prepareProjects'

const addBox = (page: Page) => page.locator('.task-add textarea')

async function editDescription(page: Page) {
	const description = page.locator('.task-view .details.content.description')
	await description.locator('.tiptap button.done-edit').click()
	const editor = description.locator('.tiptap__editor .tiptap.ProseMirror[contenteditable=true]')
	await expect(editor).toBeVisible()
	return editor
}

// The editor takes the focus a moment after it opens. That can drop the selection fill() is about to replace.
const write = (editor: Locator, text: string) => expect(async () => {
	await editor.fill(text)
	await expect(editor).toHaveText(text, {timeout: 500})
}).toPass()

const save = (page: Page) => page.locator('[data-cy="saveEditor"]').filter({hasText: 'Save'}).click()

test.describe('A description edited in two places', () => {
	async function saveElsewhere(apiContext: APIRequestContext, token: string, description: string) {
		const response = await apiContext.post('tasks/1', {
			headers: {Authorization: `Bearer ${token}`},
			data: {title: 'Shared', description},
		})
		expect(response.ok()).toBe(true)
	}

	async function storedDescription(apiContext: APIRequestContext, token: string) {
		const response = await apiContext.get('tasks/1', {headers: {Authorization: `Bearer ${token}`}})
		return (await response.json()).description
	}

	test.beforeEach(async () => {
		await createProjects(1)
		await TaskFactory.create(1, {id: 1, title: 'Shared', description: '<p>one</p>'})
	})

	test('shows both texts instead of saving over the newer one, and keeps both', async ({authenticatedPage: page, apiContext, userToken}) => {
		await page.goto('/tasks/1')
		const editor = await editDescription(page)
		await write(editor, 'one laptop')
		await saveElsewhere(apiContext, userToken, '<p>one phone</p>')
		await save(page)

		const conflict = page.locator('.description-conflict')
		await expect(conflict).toContainText('one phone')
		await expect(page.locator('.tiptap__task-description')).toContainText('one laptop')
		expect(await storedDescription(apiContext, userToken)).toBe('<p>one phone</p>')

		// Neither text depends on the page staying open.
		await page.reload()
		await expect(conflict).toContainText('one phone')
		await expect(page.locator('.tiptap__task-description')).toContainText('one laptop')

		await conflict.getByRole('button', {name: 'Keep both'}).click()
		await expect(conflict).toBeHidden()
		await expect.poll(() => storedDescription(apiContext, userToken)).toBe('<p>one phone</p><p>one laptop</p>')
	})

	test('never replaces a third text nobody has seen, and Escape offers nothing that is still there', async ({authenticatedPage: page, apiContext, userToken}) => {
		await page.goto('/tasks/1')
		await write(await editDescription(page), 'one laptop')
		await saveElsewhere(apiContext, userToken, '<p>one phone</p>')
		await save(page)
		const conflict = page.locator('.description-conflict')
		await expect(conflict).toContainText('one phone')

		const editor = await editDescription(page)
		await editor.press('End')
		await editor.pressSequentially(' and more')
		await editor.press('Escape')
		await expect(page.locator('.tiptap__task-description [contenteditable=true]')).toHaveCount(0)
		await expect(page.locator('.tiptap__task-description')).toContainText('one laptop and more')
		await expect(page.getByText('Bring it back')).toBeHidden()

		await saveElsewhere(apiContext, userToken, '<p>one tablet</p>')
		const loaded = page.waitForResponse(response => /\/tasks\/1(\?|$)/.test(response.url()) && response.request().method() === 'GET')
		await page.evaluate(() => window.dispatchEvent(new Event('focus')))
		await (await loaded).finished()
		await conflict.getByRole('button', {name: 'Keep only mine'}).click()
		await expect(conflict).toContainText('one tablet')
		expect(await storedDescription(apiContext, userToken)).toBe('<p>one tablet</p>')

		await conflict.getByRole('button', {name: 'Keep both'}).click()
		await expect(conflict).toBeHidden()
		await expect.poll(() => storedDescription(apiContext, userToken)).toBe('<p>one tablet</p><p>one laptop and more</p>')
	})

	test('starts from the newer text when the page is shown again', async ({authenticatedPage: page, apiContext, userToken}) => {
		await page.goto('/tasks/1')
		const description = page.locator('.task-view .details.content.description')
		await expect(description).toContainText('one')
		await saveElsewhere(apiContext, userToken, '<p>one phone</p>')

		await page.evaluate(() => window.dispatchEvent(new Event('focus')))
		await expect(description).toContainText('one phone')
	})
})

test.describe('Offline', () => {
	test('covers the list and leaves the half-typed task in the box', async ({authenticatedPage: page, context}) => {
		await createProjects(1)
		await page.goto('/projects/1/1')
		await addBox(page).fill('buy a new fil')

		await context.setOffline(true)
		const cover = page.locator('dialog.offline')
		await expect(cover).toContainText('You are offline')
		await page.keyboard.press('Escape')
		await page.keyboard.press('Escape')
		await expect(cover).toBeVisible()

		await context.setOffline(false)
		await expect(cover).toBeHidden()
		await expect(addBox(page)).toHaveValue('buy a new fil')
	})

	test('lets no shortcut of the page run on top of it', async ({authenticatedPage: page, context}) => {
		await createProjects(1)
		await page.goto('/projects/1/1')
		await expect(addBox(page)).toBeVisible()
		await addBox(page).blur()
		const isMac = await page.evaluate(() => navigator.userAgent.includes('Mac'))
		const search = page.locator('.quick-actions')
		const openSearch = isMac ? 'Meta+k' : 'Control+k'

		await context.setOffline(true)
		await expect(page.locator('dialog.offline')).toBeVisible()
		await page.keyboard.press(openSearch)
		await page.keyboard.press('Shift+?')
		await context.setOffline(false)
		await expect(page.locator('dialog.offline')).toBeHidden()
		await expect(page.locator('dialog[open]')).toHaveCount(0)

		await page.keyboard.press(openSearch)
		await expect(search).toBeVisible()
	})

	test('covers an open dialog on a phone and leaves its text and page alone', async ({authenticatedPage: page, context}) => {
		await page.setViewportSize({width: 402, height: 874})
		await createProjects(1)
		await page.goto('/projects/1/1')
		await expect(addBox(page)).toBeVisible()
		await page.goto('/projects/new')
		const title = page.locator('input[name=projectTitle]')
		await title.fill('Garden')

		await context.setOffline(true)
		const cover = page.locator('dialog.offline')
		await expect(cover).toBeInViewport({ratio: 1})
		await page.keyboard.press('Escape')
		await page.keyboard.press('Escape')
		await expect(cover).toBeVisible()

		await context.setOffline(false)
		await expect(cover).toBeHidden()
		await expect(page).toHaveURL(/\/projects\/new/)
		await expect(title).toHaveValue('Garden')
	})
})

test.describe('A new task the server did not get', () => {
	const lines = ['water the plants', 'call the plumber']

	test('waits in the box of its own project, also after a reload', async ({authenticatedPage: page}) => {
		await createProjects(2)
		await page.route(/\/api\/v\d\/.*tasks/, route => ['POST', 'PUT'].includes(route.request().method())
			? route.fulfill({status: 500, json: {message: 'broken'}})
			: route.continue())
		await page.goto('/projects/1/1')

		await addBox(page).fill(lines.join('\n'))
		await addBox(page).press('Enter')
		await page.locator('.menu-container a[href="/projects/2"]').click()
		await expect(page).toHaveURL(/\/projects\/2/)
		await expect(addBox(page)).toHaveValue('')

		await page.goto('/projects/1/1')
		await expect(addBox(page)).toHaveValue(lines.join('\n'))

		await page.unrouteAll()
		await addBox(page).press('Enter')
		await expect(page.locator('.tasks .task .tasktext')).toContainText(lines)
		await expect(addBox(page)).toHaveValue('')
		await page.reload()
		await expect(page.locator('.tasks .task .tasktext')).toContainText(lines)
		await expect(addBox(page)).toHaveValue('')
	})

	// The server makes the tasks, and the page never hears of it.
	const loseOneAnswer = (page: Page) => page.route(/\/tasks\/bulk$/, async route => {
		await route.fetch()
		await route.abort()
	}, {times: 1})

	for (const isReloaded of [false, true]) {
		test(`is not made twice when only the answer was lost${isReloaded ? ', also after a reload' : ''}`, async ({authenticatedPage: page}) => {
			await createProjects(1)
			await page.goto('/projects/1/1')
			await loseOneAnswer(page)

			await addBox(page).fill(lines.join('\n'))
			await addBox(page).press('Enter')
			await expect(addBox(page)).toHaveValue(lines.join('\n'))
			if (isReloaded) await page.reload()
			await expect(addBox(page)).toHaveValue(lines.join('\n'))

			await addBox(page).press('Enter')
			await expect(addBox(page)).toHaveValue('')
			await page.reload()
			await expect(page.locator('.tasks .task .tasktext')).toHaveText(lines.map(line => new RegExp(line)))
		})
	}

	test('is not written back into the browser after signing out', async ({authenticatedPage: page}) => {
		await createProjects(1)
		await page.goto('/projects/1/1')
		let end!: () => void
		const held = new Promise<void>(resolve => { end = resolve })
		let ended!: () => void
		const isOver = new Promise<void>(resolve => { ended = resolve })
		await page.route(/\/tasks\/bulk$/, async route => {
			await held
			await route.abort()
			ended()
		})
		await addBox(page).fill('secret')
		await addBox(page).press('Enter')
		await expect(addBox(page)).toHaveValue('')
		const stored = () => page.evaluate(() => JSON.stringify(localStorage))
		expect(await stored()).toContain('secret')

		await page.locator('.navbar .username-dropdown-trigger').click()
		await page.locator('.navbar .dropdown-item').filter({hasText: 'Logout'}).click()
		await expect(page).toHaveURL(/\/login/)
		end()
		await isOver
		// Whatever follows from the failed request has run once a later one is answered.
		await page.evaluate(() => fetch('/').then(answer => answer.text()))
		expect(await stored()).not.toContain('secret')
	})
})
