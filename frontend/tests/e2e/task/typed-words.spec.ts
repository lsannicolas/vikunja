import type {APIRequestContext, Page} from '@playwright/test'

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
		await editor.fill('one laptop')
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

	test('covers an open dialog on a phone and leaves its text and page alone', async ({authenticatedPage: page, context}) => {
		await page.setViewportSize({width: 402, height: 874})
		await createProjects(1)
		await page.goto('/projects/1/1')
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
})
