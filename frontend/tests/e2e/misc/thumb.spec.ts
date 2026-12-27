import {test, expect} from '../../support/fixtures'
import {BucketFactory} from '../../factories/bucket'
import {ProjectFactory} from '../../factories/project'
import {ProjectViewFactory} from '../../factories/project_view'
import {TaskFactory} from '../../factories/task'
import {TaskBucketFactory} from '../../factories/task_buckets'
import {TaskAssigneeFactory} from '../../factories/task_assignee'
import {TaskCommentFactory} from '../../factories/task_comment'
import {LabelFactory} from '../../factories/labels'
import {LabelTaskFactory} from '../../factories/label_task'

const touch = test.extend({viewport: {width: 320, height: 680}, hasTouch: true})

touch('phone controls fit a thumb in the header, board, menu and task', async ({authenticatedPage: page}) => {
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

	for (const [width, height] of [[767, 680], [844, 390], [960, 700], [1024, 768]]) {
		await page.setViewportSize({width, height})
		await check('.navbar')
		await check('.switch-view-container')
		await check('.bucket-header')
		await check('.menu-container')
	}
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

touch('Recent opens the last five distinct tasks by keyboard across reloads', async ({authenticatedPage: page}) => {
	const [project] = await ProjectFactory.create(1, {identifier: 'SL'})
	await TaskFactory.create(6, {project_id: project.id, title: (id: number) => `مواعيد 🌱 ${id}${id === 3 ? 'a'.repeat(120) : ''}`})
	for (const id of [1, 2, 3, 4, 5, 6, 2]) {
		await page.goto(`/tasks/${id}`)
		await expect(page.locator('.task-view h1')).toContainText(String(id))
	}
	const pending = Promise.withResolvers<void>()
	let reads = 0
	await page.route(/\/api\/v2\/tasks\/\d+(?:\?|$)/, async route => {
		reads++
		await pending.promise
		await route.continue()
	})
	await page.goto('/')
	await expect(page.locator('.menu-show-button')).toBeVisible()
	expect(reads).toBe(0)
	await page.locator('.menu-show-button').click()
	await expect.poll(() => reads).toBe(5)
	const projectTop = () => page.locator('.project-menu-title').first().evaluate(el => el.getBoundingClientRect().top)
	const before = await projectTop()
	expect.soft(await page.locator('.recent-tasks li[aria-hidden=true]').count()).toBe(5)
	pending.resolve()
	const recent = page.getByRole('navigation', {name: 'Recent'})
	const links = recent.getByRole('link')
	await expect(links).toHaveCount(5)
	expect.soft(await projectTop()).toBe(before)
	expect.soft(await links.last().getAttribute('title')).toBe('مواعيد 🌱 3' + 'a'.repeat(120))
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

touch('card removal controls leave avatars and label names safe, and checklists compact', async ({authenticatedPage: page}) => {
	const checklist = '<ul data-type="taskList"><li data-type="taskItem" data-checked="false"><div><p>Pack</p></div></li></ul>'
	await ProjectFactory.create(1)
	await TaskFactory.create(1, {description: checklist})
	await TaskAssigneeFactory.create(1)
	await TaskCommentFactory.create(1, {comment: checklist})
	await LabelFactory.create(1, {title: 'i'})
	await LabelTaskFactory.create(1)
	await page.goto('/tasks/1')
	const task = page.locator('.task-view')
	await expect(task.locator('.remove-assignee')).toBeVisible()
	expect.soft(await task.locator('.remove-assignee').boundingBox()).toMatchObject({width: 18, height: 18})
	const boxes = task.locator('.tiptap input[type=checkbox]')
	await expect(boxes).toHaveCount(2)
	expect.soft(await boxes.evaluateAll(inputs => inputs.map(input => input.getBoundingClientRect().height))).toEqual([13, 13])
	for (const target of ['.assignee img', '.tag:has(.delete)', '.tag:has(.delete) > span']) {
		const item = task.locator(target).first()
		await item.scrollIntoViewIfNeeded()
		expect.soft(await item.evaluate(el => {
			const {x, y, width, height} = el.getBoundingClientRect()
			return document.elementFromPoint(x + width / 2, y + height / 2)?.closest('button')
		}), target).toBeNull()
	}
})

touch('nested projects stay indented in either direction', async ({authenticatedPage: page}) => {
	await ProjectFactory.create(1, {title: 'Home'})
	await ProjectFactory.create(1, {id: 2, title: 'Garden', parent_project_id: 1}, false)
	await page.goto('/')
	await page.locator('.menu-show-button').click()
	const names = page.locator('.menu-container .project-menu-title')
	await expect(names).toHaveText(['Home', 'Garden'])
	for (const width of [320, 390]) {
		await page.setViewportSize({width, height: 680})
		for (const dir of ['ltr', 'rtl']) {
			await page.evaluate(dir => { document.documentElement.dir = dir }, dir)
			const [parent, child] = await names.evaluateAll((els, dir) => els.map(el => {
				const rect = el.getBoundingClientRect()
				return dir === 'ltr' ? rect.left : -rect.right
			}), dir)
			expect.soft(child - parent, `${width} ${dir}`).toBeGreaterThanOrEqual(12)
		}
	}
})
