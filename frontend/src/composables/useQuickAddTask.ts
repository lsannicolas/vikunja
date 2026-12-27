import {computed} from 'vue'
import {useRouter} from 'vue-router'
import type {Task, Label} from '@/client/generated'
import {
	type NewTaskRelation,
	useUpdateTaskMutation,
	taskWriteBody,
	useCreateTaskMutation,
	useBulkCreateTasksMutation,
	useAddTaskAssigneeMutation,
	useAddTaskLabelMutation,
} from '@/client/queries/taskMutations'
import {ensureLabels, refreshLabels, getLabelByExactTitle, useCreateLabelMutation} from '@/client/queries/labels'
import {LEASE_BOARD_TITLE} from '@/client/queries/leases'
import {ensureProjects, findProjectByExactTitle, projectsQuery} from '@/client/queries/projects'
import {queryClient} from '@/client/queryClient'
import {searchProjectUsers} from '@/client/queries/userSearch'
import type {SendTry} from '@/composables/useUnsentTasks'
import {useAuthStore} from '@/stores/auth'
import {useConfigStore} from '@/stores/config'
import {parseTaskText, PREFIXES} from '@/modules/quickAddMagic'
import {buildQuickAddTask} from '@/helpers/task'
import {getRandomColorHex} from '@/helpers/color/randomColor'
import {runWrites} from '@/helpers/runWrites'
import {error} from '@/message'
import {i18n} from '@/i18n'
import {taskRemindersFromSettings} from '@/helpers/userSettings'
import {
	assertClientRequestContext,
	captureClientRequestContext,
	type ClientRequestContext,
} from '@/client/requestContext'

interface ResolvedLabels {
	labels: Label[]
	skipped: string[]
}

export function reportSkippedLabels(skipped: string[]) {
	if (!skipped.length) return
	error({message: i18n.global.t('task.label.createFailed', {labels: skipped.join(', ')})})
}

export function useQuickAddTask() {
	const create = useCreateTaskMutation()
	const bulk = useBulkCreateTasksMutation()
	const update = useUpdateTaskMutation()
	const addAssignee = useAddTaskAssigneeMutation()
	const addLabel = useAddTaskLabelMutation()
	const createLabel = useCreateLabelMutation()
	const auth = useAuthStore()
	const config = useConfigStore()
	const router = useRouter()

	// Fork: agent leases come from the lease API. A task added while that board is open goes to the default project.
	// The sidebar has the projects loaded; a list that failed to load must not hold up the task.
	function notLeaseBoard(id: number) {
		const projects = queryClient.getQueryData(projectsQuery().queryKey)?.projects ?? []
		if (projects.find(item => item.id === id)?.title !== LEASE_BOARD_TITLE) return id
		return auth.settings.default_project_id ?? 0
	}

	async function findProjectId({project, projectId}: {project?: string | null, projectId: number}) {
		if (project) {
			const {projects} = await ensureProjects()
			const found = findProjectByExactTitle(projects, project)
				?? projects.find(item => item.identifier?.toLowerCase() === project.toLowerCase())
			if (found?.id && found.title !== LEASE_BOARD_TITLE) return found.id
		}
		const routeProjectId = Number(router.currentRoute.value.params.projectId)
		const id = notLeaseBoard(routeProjectId > 0 ? routeProjectId : projectId)
		if (id <= 0) throw new Error('NO_PROJECT')
		return id
	}

	async function ensureLabelsExist(titles: string[], context = captureClientRequestContext()): Promise<ResolvedLabels> {
		const wanted = [...new Set(titles)]
		if (!wanted.length) return {labels: [], skipped: []}
		assertClientRequestContext(context)
		let labels: Label[] = []
		try {
			labels = await ensureLabels()
			if (wanted.some(title => !getLabelByExactTitle(labels, title))) labels = await refreshLabels()
		} catch {
			assertClientRequestContext(context)
		}
		const found = await Promise.all(wanted.map(async title => {
			assertClientRequestContext(context)
			const existing = getLabelByExactTitle(labels, title)
			if (existing) return {title, label: existing}
			// A label must never fail the task it belongs to; the caller summarises what was skipped.
			try {
				return {title, label: await createLabel.mutateAsync({title, hex_color: getRandomColorHex()})}
			} catch {
				assertClientRequestContext(context)
				return {title, label: undefined}
			}
		}))
		return {
			labels: found.map(({label}) => label).filter((label): label is Label => label !== undefined),
			skipped: found.filter(({label}) => label === undefined).map(({title}) => title),
		}
	}

	async function build(input: Partial<Task>, context: ClientRequestContext) {
		const mode = auth.settings.frontend_settings.quick_add_magic_mode
		const parsed = parseTaskText(input.title ?? '', mode)
		// A title that is only magic stays a literal title: nothing parsed out of it may move or decorate the task.
		const magicOnly = !parsed.text
		const project_id = await findProjectId({
			project: magicOnly ? null : parsed.project,
			projectId: input.project_id ?? 0,
		})
		assertClientRequestContext(context)
		const matches = magicOnly ? [] : await Promise.all(parsed.assignees.map(async match => {
			const users = await searchProjectUsers(project_id, match)
			const query = match.toLowerCase()
			const user = users.find(user => [user.username, user.name, user.email].some(value => users.length === 1
				? value?.toLowerCase().includes(query)
				: value?.toLowerCase() === query))
			return user ? {...user, match} : undefined
		}))
		assertClientRequestContext(context)
		const defaults = taskRemindersFromSettings(auth.settings.frontend_settings.quick_add_default_reminders)
		return {
			task: buildQuickAddTask(
				parsed,
				{...input, project_id},
				PREFIXES[mode],
				matches.filter(user => user !== undefined),
				defaults,
			),
			parsedLabels: magicOnly ? [] : parsed.labels,
		}
	}

	async function addLabelsToTask(
		{task, parsedLabels}: {task: Task, parsedLabels: string[]},
		context = captureClientRequestContext(),
	) {
		const {labels, skipped} = await ensureLabelsExist(parsedLabels, context)
		await runWrites(labels, label => {
			assertClientRequestContext(context)
			return addLabel.mutateAsync({taskId: task.id!, label: {...label, id: label.id!}})
		}, config.concurrent_writes)
		return {task: {...task, labels: [...(task.labels ?? []), ...labels]}, skipped}
	}

	async function finishTask(task: Task, built: Awaited<ReturnType<typeof build>>, context: ClientRequestContext) {
		assertClientRequestContext(context)
		await runWrites(built.task.assignees ?? [], user => {
			assertClientRequestContext(context)
			return addAssignee.mutateAsync({taskId: task.id!, user: {...user, id: user.id!}})
		}, config.concurrent_writes)
		return addLabelsToTask(
			{task: {...task, assignees: built.task.assignees}, parsedLabels: built.parsedLabels},
			context,
		)
	}

	async function createNewTask(input: Partial<Task>, link?: NewTaskRelation) {
		const context = captureClientRequestContext()
		const built = await build(input, context)
		assertClientRequestContext(context)
		const created = await create.mutateAsync({...built.task, project_id: built.task.project_id!, ...(link && {link})})
		// The task exists by now. Failing here would have the caller offer to create it again.
		try {
			const {task, skipped} = await finishTask(created, built, context)
			reportSkippedLabels(skipped)
			return task
		} catch {
			assertClientRequestContext(context)
			return created
		}
	}

	async function createNewTasksBulk(entries: {title: string, project_id: number}[], attempt?: SendTry) {
		const context = captureClientRequestContext()
		const built = await Promise.all(entries.map(entry => build(entry, context)))
		assertClientRequestContext(context)
		const tasks = attempt?.tasks?.length === built.length ? attempt.tasks : built.map(item => item.task)
		if (attempt) attempt.tasks = tasks
		const result = await bulk.mutateAsync({tasks, sendId: attempt?.id})
		// The idempotency key covers the body too. Recover the exact create, then
		// patch only the changed fields. Keep the original request until both succeed.
		if (attempt?.edited && tasks.length === 1 && result.tasks[0]?.id) {
			const before = taskWriteBody(tasks[0])
			const after = taskWriteBody(built[0].task)
			const changes = Object.fromEntries(Object.entries(after).filter(([key, value]) =>
				JSON.stringify(value) !== JSON.stringify(before[key as keyof typeof before]),
			))
			if (Object.keys(changes).length) {
				assertClientRequestContext(context)
				try {
					result.tasks[0] = await update.mutateAsync({...changes, id: result.tasks[0].id})
				} catch (error) {
					return {...result, tasks: [null], error}
				}
			}
		}
		// What the server refused was not made, so the next try may turn out differently.
		if (attempt) attempt.tasks = result.isUnanswered ? tasks.filter((_task, index) => !result.tasks[index]) : undefined
		await runWrites(built.map((item, index) => ({item, index})), async ({item, index}) => {
			const task = result.tasks[index]
			if (!task) return
			// `error` stays reserved for failed creates: the caller restores the typed title on it.
			try {
				result.tasks[index] = (await finishTask(task, item, context)).task
			} catch {
				assertClientRequestContext(context)
			}
		}, config.concurrent_writes)
		return result
	}

	return {
		isLoading: computed(() => [create, bulk, addAssignee, addLabel].some(mutation => mutation.isPending.value)),
		createNewTask,
		createNewTasksBulk,
		findProjectId,
		ensureLabelsExist,
	}
}
