import {test, expect} from '../../support/fixtures'
import {BucketFactory} from '../../factories/bucket'
import {LabelFactory} from '../../factories/labels'
import {ProjectFactory} from '../../factories/project'
import {ProjectViewFactory} from '../../factories/project_view'
import {TaskFactory} from '../../factories/task'
import {TaskBucketFactory} from '../../factories/task_buckets'

// The room Safari gives Slate on an iPhone Duo. Open on its side it is wider than Vikunja's phone layout.
const FOLDED = {width: 382, height: 678}
const OPEN_SIDE = {width: 867, height: 587}

test.describe('Phone layout', () => {
	test.use({viewport: OPEN_SIDE, hasTouch: true})

	test('keeps the side menu shut until asked for, and the same button shuts it', async ({authenticatedPage: page}) => {
		await page.goto('/')
		const menu = page.locator('.menu-container')
		const button = page.locator('.menu-show-button')

		await expect(button).toHaveAttribute('aria-expanded', 'false')
		await expect(menu).not.toBeInViewport()
		await button.click()
		await expect(menu).toBeInViewport()
		await button.click()
		await expect(menu).not.toBeInViewport()

		await button.click()
		await menu.getByRole('link', {name: 'Labels'}).click()
		await expect(page).toHaveURL(/\/labels$/)
		await expect(menu).not.toBeInViewport()
	})

	test('a task opened from a board can be closed with its X', async ({authenticatedPage: page}) => {
		const [project] = await ProjectFactory.create(1)
		const [view] = await ProjectViewFactory.create(1, {id: 1, project_id: project.id, view_kind: 3, bucket_configuration_mode: 1})
		const [bucket] = await BucketFactory.create(1, {project_view_id: view.id})
		const [task] = await TaskFactory.create(1, {project_id: project.id})
		await TaskBucketFactory.create(1, {task_id: task.id, bucket_id: bucket.id, project_view_id: view.id})

		await page.goto(`/projects/${project.id}/${view.id}`)
		// On a touch screen the drag handle lies over the card and passes a tap on.
		await page.locator('.kanban .task-item').filter({hasText: task.title}).click()
		const dialog = page.locator('dialog[open]')
		await expect(dialog.locator('h1.title.input')).toHaveText(task.title)

		// A real click: it fails when something lies over the button.
		await dialog.getByRole('button', {name: 'Close dialog'}).click()
		await expect(dialog).toBeHidden()
	})

	test('a label is edited in a pop-up that is wholly on screen', async ({authenticatedPage: page, currentUser}) => {
		const [label] = await LabelFactory.create(1, {created_by_id: currentUser.id})
		await page.goto('/labels')
		await page.getByRole('button', {name: 'Edit Label'}).click()

		const dialog = page.locator('dialog[open]').filter({hasText: 'Edit Label'})
		await expect(dialog.getByRole('button', {name: 'Close'}).last()).toBeInViewport()
		await dialog.getByLabel('Title').fill('Renamed on the phone')
		await dialog.getByRole('button', {name: 'Save'}).click()
		await expect(dialog).toBeHidden()

		await page.reload()
		await expect(page.locator('.labels-list')).toContainText('Renamed on the phone')
		await expect(page.locator('.labels-list')).not.toContainText(label.title)
	})

	test('saving one label slowly does not close the pop-up of the next', async ({authenticatedPage: page, currentUser}) => {
		await LabelFactory.create(2, {title: 'Label {increment}', created_by_id: currentUser.id})
		await page.goto('/labels')
		const edit = page.getByRole('button', {name: 'Edit Label'})
		const dialog = page.locator('dialog[open]').filter({hasText: 'Edit Label'})

		let answer = () => {}
		const held = new Promise<void>(resolve => answer = resolve)
		await page.route(/\/api\/v\d\/labels\/\d+$/, async route => {
			await held
			await route.continue()
		})

		await edit.first().click()
		await dialog.getByLabel('Title').fill('First, renamed')
		await dialog.getByRole('button', {name: 'Save'}).click()
		await dialog.getByRole('button', {name: 'Close', exact: true}).click()
		await expect(dialog).toBeHidden()
		await edit.last().click()
		await dialog.getByLabel('Title').fill('Second, still typing')

		answer()
		// The list shows the new name at once. The message comes when the save is through.
		await expect(page.locator('.global-notification')).toContainText('The label was successfully updated.')
		// A pop-up that was closed fades out first, so look once that would be over.
		await page.waitForTimeout(600)
		await expect(dialog.getByLabel('Title')).toHaveValue('Second, still typing')
	})
})

test.describe('Phone layout, folded', () => {
	test.use({viewport: FOLDED, hasTouch: true})

	test('settings are picked from a list and the chosen page is in view', async ({authenticatedPage: page}) => {
		await page.goto('/user/settings/general')
		const section = page.getByRole('combobox', {name: 'Section'})
		await expect(section).toHaveValue('user.settings.general')

		await section.selectOption({label: 'API Tokens'})
		await expect(page).toHaveURL(/api-tokens$/)
		await expect(page.locator('.view').getByText('API Tokens').first()).toBeInViewport()
	})

	test('a pop-up stays on screen in a right-to-left language', async ({authenticatedPage: page, currentUser}) => {
		await LabelFactory.create(1, {created_by_id: currentUser.id})
		await page.goto('/labels')
		await page.evaluate(() => document.documentElement.dir = 'rtl')
		await page.getByRole('button', {name: 'Edit Label'}).click()

		const box = await page.locator('dialog[open] .modal-content').boundingBox()
		expect(box?.x).toBe(0)
		expect(box?.y).toBeGreaterThanOrEqual(0)
	})

	test('a new saved filter can be closed without making one', async ({authenticatedPage: page}) => {
		await page.goto('/projects')
		await page.goto('/filters/new')
		const dialog = page.locator('dialog[open]').filter({hasText: 'New Saved Filter'})
		await dialog.getByRole('button', {name: 'Close', exact: true}).click()
		await expect(dialog).toBeHidden()
	})
})
