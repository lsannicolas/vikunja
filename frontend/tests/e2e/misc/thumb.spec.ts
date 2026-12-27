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

test('Recent opens the last five distinct tasks by keyboard across reloads', async ({authenticatedPage: page}) => {
	const [project] = await ProjectFactory.create(1, {identifier: 'SL'})
	await TaskFactory.create(6, {project_id: project.id, title: (id: number) => `مواعيد 🌱 ${id}${id === 3 ? 'a'.repeat(120) : ''}`})
	for (const id of [1, 2, 3, 4, 5, 6, 2]) {
		await page.goto(`/tasks/${id}`)
		await expect(page.locator('.task-view h1')).toContainText(String(id))
	}
	await page.goto('/')
	await page.locator('.menu-show-button').click()
	const recent = page.getByRole('navigation', {name: 'Recent'})
	const links = recent.getByRole('link')
	await expect(links).toHaveCount(5)
	await expect(links).toHaveText([2, 6, 5, 4, 3].map(id => new RegExp(`SL-${id}.*مواعيد 🌱 ${id}`)))
	await page.addStyleTag({content: 'html { font-size: 200% !important; }'})
	expect(await page.locator('.menu-container').evaluate(el => el.scrollWidth - el.clientWidth)).toBe(0)
	await links.first().press('Enter')
	await expect(page.locator('.task-view h1')).toContainText('مواعيد 🌱 2')
})

test('desktop Recent drops missing and forbidden tasks but retries a temporary failure', async ({authenticatedPage: page}) => {
	await page.setViewportSize({width: 1440, height: 900})
	const [project] = await ProjectFactory.create(1, {identifier: 'SL'})
	await TaskFactory.create(3, {project_id: project.id, title: (id: number) => `Visit ${id}`})
	for (const id of [1, 2, 3]) {
		await page.goto(`/tasks/${id}`)
		await expect(page.locator('.task-view h1')).toHaveText(`Visit ${id}`)
	}

	const attempted: number[] = []
	const reads = /\/api\/v2\/tasks\/([123])(?:\?|$)/
	await page.route(reads, route => {
		const id = Number(route.request().url().match(reads)?.[1])
		attempted.push(id)
		return route.fulfill({status: [0, 403, 404, 500][id], json: {detail: 'unavailable'}})
	})
	await page.goto('/')
	await expect.poll(() => [...attempted].sort()).toEqual([1, 2, 3])
	await expect.poll(() => page.evaluate(() => {
		const key = Object.keys(localStorage).find(k => k.startsWith('recentTasks:'))
		return key && localStorage.getItem(key)
	})).toBe('[3]')
	await expect(page.locator('.global-notification .vue-notification')).toHaveCount(0)
	await page.unroute(reads)
	await page.reload()
	const links = page.getByRole('navigation', {name: 'Recent'}).getByRole('link')
	await expect(links).toHaveCount(1)
	await expect(links).toContainText('Visit 3')
	expect(await page.locator('.top-menu .menu-list a[href="/"]').evaluate(el => el.clientHeight)).toBe(42)
})
