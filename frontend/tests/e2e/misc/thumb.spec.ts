import {test, expect} from '../../support/fixtures'
import {BucketFactory} from '../../factories/bucket'
import {ProjectFactory} from '../../factories/project'
import {ProjectViewFactory} from '../../factories/project_view'
import {TaskFactory} from '../../factories/task'
import {TaskBucketFactory} from '../../factories/task_buckets'

test.use({viewport: {width: 320, height: 680}, hasTouch: true})

test('phone controls fit a thumb in the header, board, menu and task', async ({authenticatedPage: page}) => {
	const [project] = await ProjectFactory.create(1, {description: 'Notes'})
	const [view] = await ProjectViewFactory.create(1, {project_id: project.id, view_kind: 3, bucket_configuration_mode: 1})
	const [bucket] = await BucketFactory.create(1, {project_view_id: view.id})
	const [task] = await TaskFactory.create(1, {project_id: project.id})
	await TaskBucketFactory.create(1, {task_id: task.id, bucket_id: bucket.id, project_view_id: view.id})
	await page.goto(`/projects/${project.id}/${view.id}`)
	const card = page.locator('.kanban .task-item').first()
	await expect(card).toBeVisible()

	async function check(scope: string) {
		const controls = page.locator(scope).locator('button:visible, a:visible, [contenteditable=true]:visible')
		await expect(controls.first()).toBeVisible()
		const small = await controls.evaluateAll(elements => elements.filter(el => {
			const {width, height} = el.getBoundingClientRect()
			return width < 44 || height < 44
		}).map(el => el.getAttribute('aria-label') || el.className))
		expect.soft(small, scope).toEqual([])
		expect.soft(await page.locator(scope).evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
	}

	await page.setViewportSize({width: 767, height: 680})
	await check('.navbar')
	await page.setViewportSize({width: 320, height: 680})
	await check('.navbar')
	await check('.switch-view-container')
	await check('.bottom-banners')
	const menu = page.locator('.menu-show-button')
	await menu.click()
	await check('.menu-container')
	await menu.click()
	await card.click()
	await expect(page.locator('.task-view .editor-toolbar').first()).toBeVisible()
	await check('.task-view')
	const heading = page.locator('.task-properties')
	await expect(heading).toHaveCSS('flex-direction', 'row')
	await page.addStyleTag({content: 'html { font-size: 200% !important; }'})
	await check('.task-view')
})
