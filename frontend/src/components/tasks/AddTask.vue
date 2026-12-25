<template>
	<div
		ref="taskAdd"
		class="task-add"
	>
		<div class="add-task__field field">
			<p class="control task-input-wrapper">
				<label
					class="is-sr-only"
					:for="textareaId"
				>
					{{ $t('project.list.addPlaceholder') }}
				</label>
				<span class="icon is-small task-icon">
					<Icon icon="tasks" />
				</span>
				<textarea
					:id="textareaId"
					ref="newTaskInput"
					v-model="newTaskTitle"
					v-focus="autofocus"
					class="add-task-textarea input"
					:class="{'textarea-empty': newTaskTitle === ''}"
					:placeholder="$t('project.list.addPlaceholder')"
					rows="1"
					@keydown="resetEmptyTitleError"
					@keydown.enter="handleEnter"
					@keydown.esc="blurTaskInput"
				/>
				<QuickAddMagic
					:highlight-hint-icon="taskAddHovered"
				/>
			</p>
			<p class="control">
				<XButton
					class="add-task-button"
					:disabled="newTaskTitle === '' || showLoading || undefined"
					icon="plus"
					:loading="adding"
					:aria-label="$t('project.list.add')"
					@click="addTask()"
				>
					<span class="button-text">
						{{ $t('project.list.add') }}
					</span>
				</XButton>
			</p>
		</div>
		<Expandable :open="errorMessage !== ''">
			<p
				v-if="errorMessage !== ''"
				class="pbs-3 mbs-0 help is-danger"
			>
				{{ errorMessage }}
			</p>
		</Expandable>
	</div>
</template>

<script setup lang="ts">
import {assertClientRequestContext, captureClientRequestContext} from '@/client/requestContext'
import {useCreateTaskRelationMutation} from '@/client/queries/taskMutations'
import {computed, ref} from 'vue'
import {useI18n} from 'vue-i18n'
import {useElementHover} from '@vueuse/core'
import {useRouter} from 'vue-router'

import {RELATION_KIND} from '@/types/IRelationKind'
import type {Task as ITask} from '@/client/generated'

import Expandable from '@/components/base/Expandable.vue'
import QuickAddMagic from '@/components/tasks/partials/QuickAddMagic.vue'
import {parseSubtasksViaIndention, type TaskWithParent} from '@/helpers/parseSubtasksViaIndention'
import {getLabelsFromPrefix} from '@/modules/quickAddMagic'
import {runWrites} from '@/helpers/runWrites'
import {error} from '@/message'

import {useAuthStore} from '@/stores/auth'
import {useConfigStore} from '@/stores/config'
import {reportSkippedLabels, useQuickAddTask} from '@/composables/useQuickAddTask'
import {useUnsentTasks, type SendTry} from '@/composables/useUnsentTasks'

import {useAutoHeightTextarea} from '@/composables/useAutoHeightTextarea'
import {useDelayedLoading} from '@/composables/useDelayedLoading'

const {autofocus = true, projectId = undefined} = defineProps<{
	autofocus?: boolean,
	// The list the box belongs to. What was typed there and not sent is kept for it.
	projectId?: number,
}>()

const emit = defineEmits<{
	tasksAdded: [tasks: ITask[]],
}>()

const textareaId = computed(() => `task-add-textarea-${Math.random().toString(36).substr(2, 9)}`)

const {typed: newTaskTitle, handOver} = useUnsentTasks(() => projectId)
const {textarea: newTaskInput} = useAutoHeightTextarea(newTaskTitle)

const {t} = useI18n({useScope: 'global'})
const authStore = useAuthStore()
const configStore = useConfigStore()
const {createNewTasksBulk, findProjectId, ensureLabelsExist} = useQuickAddTask()
// From the first tap until everything is saved, labels included.
const adding = ref(false)
const showLoading = useDelayedLoading(adding)
const createRelationMutation = useCreateTaskRelationMutation()
const router = useRouter()

// enable only if we don't have a modal
// onStartTyping(() => {
// 	if (newTaskInput.value === null || document.activeElement === newTaskInput.value) {
// 		return
// 	}
// 	newTaskInput.value.focus()
// })

const taskAdd = ref<HTMLElement | null>(null)
const taskAddHovered = useElementHover(taskAdd)

const errorMessage = ref('')

function resetEmptyTitleError() {
	if (!newTaskTitle.value) {
		errorMessage.value = ''
	}
}

async function addTask() {
	if (adding.value) {
		return
	}

	if (newTaskTitle.value === '') {
		errorMessage.value = t('project.create.addTitleRequired')
		return
	}
	errorMessage.value = ''

	adding.value = true
	try {
		await handOver(createTasks)
	} catch (e) {
		if (e instanceof Error && e.message === 'NO_PROJECT') {
			errorMessage.value = t('project.create.addProjectRequired')
			return
		}
		throw e
	} finally {
		adding.value = false
	}
}

// The lines that failed, indented only below a parent that failed too.
function failedLines(lines: TaskWithParent[], created: Map<number, ITask>) {
	const depths = new Map<number, number>()
	return lines.flatMap(({title, parentIndex}, index) => {
		if (title === '' || created.has(index)) {
			return []
		}
		const parentDepth = depths.get(parentIndex ?? -1)
		const depth = parentDepth === undefined ? 0 : parentDepth + 1
		depths.set(index, depth)
		return [`${'  '.repeat(depth)}${title}`]
	}).join('\n')
}

// Answers with the lines that are not on the server.
async function createTasks(text: string, attempt: SendTry): Promise<string> {
	const context = captureClientRequestContext()
	const magicMode = authStore.settings.frontend_settings.quick_add_magic_mode
	const lines = parseSubtasksViaIndention(text, magicMode)

	let currentProjectId = authStore.settings.default_project_id
	if (typeof router.currentRoute.value.params.projectId !== 'undefined') {
		currentProjectId = Number(router.currentRoute.value.params.projectId)
	}

	// We ensure all labels exist prior to passing them down to the create task method
	// In the store it will only ever see one task at a time so there's no way to reliably
	// check if a new label was created before (because everything happens async).
	const allLabels = lines.map(({title}) => getLabelsFromPrefix(title, magicMode) ?? [])
	const requestedLabels = [...new Set(allLabels.flat())]
	const {skipped} = await ensureLabelsExist(requestedLabels, context)
	assertClientRequestContext(context)

	// Skipped labels (e.g. link shares may not create them) don't block task creation; just tell the user.
	reportSkippedLabels(skipped)

	const entries = await Promise.all(lines
		.map(({title, project}, line) => ({title, project, line}))
		.filter(({title}) => title !== '')
		.map(async ({title, project, line}) => ({
			line,
			title,
			project_id: (project !== null
				? await findProjectId({project, projectId: 0})
				: currentProjectId) || authStore.settings.default_project_id || 0,
		})))

	// Input like a lone bullet passes the empty check but parses to nothing.
	if (entries.length === 0) {
		errorMessage.value = t('project.create.addTitleRequired')
		return text
	}

	assertClientRequestContext(context)
	const bulk = await createNewTasksBulk(entries.map(({title, project_id}) => ({title, project_id})), attempt)
	const created = new Map<number, ITask>()
	entries.forEach(({line}, index) => {
		const task = bulk.tasks[index]
		if (task) {
			created.set(line, task)
		}
	})

	const createRelation = async ({parentIndex}: TaskWithParent, line: number) => {
		const task = created.get(line)
		const parent = created.get(parentIndex ?? -1)
		if (!task || !parent) {
			return
		}

		assertClientRequestContext(context)
		await createRelationMutation.mutateAsync({
			taskId: task.id!,
			other_task_id: parent.id,
			relation_kind: RELATION_KIND.PARENTTASK,
		})
	}

	try {
		await runWrites([...lines.entries()], ([index, line]) => createRelation(line, index), configStore.concurrent_writes)
	} catch (e) {
		// The tasks themselves exist by now — reporting and moving on beats
		// restoring the input and letting the user duplicate all of them.
		error(e)
	}

	assertClientRequestContext(context)
	if (created.size > 0) {
		emit('tasksAdded', [...created.values()])
	}

	if (bulk.error === null) return ''
	error(bulk.error)
	return created.size === 0 ? text : failedLines(lines, created)
}

function handleEnter(e: KeyboardEvent) {
	// when pressing shift + enter we want to continue as we normally would. Otherwise, we want to create 
	// the new task(s). The vue event modifier don't allow this, hence this method.
	if (e.shiftKey) {
		return
	}

	if (e.isComposing) {
		return
	}

	e.preventDefault()
	return addTask()
}

function focusTaskInput() {
	newTaskInput.value?.focus()
}

function blurTaskInput() {
	newTaskInput.value?.blur()
}

defineExpose({
	focusTaskInput,
})
</script>

<style lang="scss" scoped>
.task-add,
	// overwrite bulma styles
.task-add .add-task__field {
	margin-block-end: 0;
}

.task-add .add-task__field {
	display: flex;
	justify-content: flex-start;
	gap: .75rem;

	.control {
		flex-shrink: 0;
		margin-block-end: 0;
	}

	// The field gives way on a narrow phone, so the button stays on screen.
	.task-input-wrapper {
		flex-shrink: 1;
		min-inline-size: 0;
	}
}

.task-input-wrapper {
	position: relative;
	flex-shrink: 1;
	flex-grow: 1;

	textarea {
		padding-inline: 2.5rem;
	}

	.icon {
		color: var(--grey-300);
	}

	.task-icon, 
	:deep(.quick-add-magic-trigger-btn) {
		position: absolute;
		inset-block-start: .75rem;
	}

	:deep(.quick-add-magic-trigger-btn) {
		inset-inline-end: .75rem;
	}

	.task-icon {
		inset-inline-start: 1rem;
	}
}

.add-task-button {
	block-size: 100% !important;

	@media screen and (max-width: $tablet) {
		.button-text {
			display: none;
		}

		:deep(.icon) {
			margin: 0 !important;
		}
	}
}

.add-task-textarea {
	transition: border-color $transition;
	resize: none;
}

// Adding this class when the textarea has no text prevents the textarea from wrapping the placeholder.
.textarea-empty {
	white-space: nowrap;
	text-overflow: ellipsis;
}

.control .icon {
	transition: all $transition;
	z-index: 4;
}
</style>

<style>
button.show-helper-text {
	inset-inline-end: 0;
}
</style>
