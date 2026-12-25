<template>
	<div
		:class="{'d-print-none': isEmpty}"
	>
		<h2 class="task-section-title">
			<span class="icon is-grey">
				<Icon icon="align-left" />
			</span>
			{{ $t('task.attributes.description') }}
			<CustomTransition name="fade">
				<span
					v-if="saveState === 'saving'"
					class="is-small is-inline-flex"
					aria-hidden="true"
				>
					<span class="loader is-inline-block mie-2" />
					{{ $t('misc.saving') }}
				</span>
				<span
					v-else-if="saveState === 'saved'"
					class="is-small has-text-success"
					aria-hidden="true"
				>
					<Icon icon="check" />
					{{ $t('misc.saved') }}
				</span>
			</CustomTransition>
		</h2>
		<!-- Outside the h2 so the heading keeps a stable accessible name -->
		<span
			class="is-sr-only"
			role="status"
			aria-live="polite"
		>{{ saveStateAnnouncement }}</span>
		<Editor
			v-model="description"
			class="tiptap__task-description"
			:is-edit-enabled="canWrite"
			:upload-callback="uploadCallback"
			:placeholder="$t('task.description.placeholder')"
			:show-save="true"
			edit-shortcut="KeyE"
			:enable-discard-shortcut="true"
			:enable-mentions="true"
			:project-id="modelValue.project_id"
			:storage-key="descriptionStorageKey"
			@update:modelValue="saveWithDelay"
			@save="save"
			@discard="discard"
		/>
	</div>
</template>

<script setup lang="ts">
import {ref, computed, watch, onBeforeUnmount} from 'vue'
import {onBeforeRouteLeave} from 'vue-router'
import {useI18n} from 'vue-i18n'

import CustomTransition from '@/components/misc/CustomTransition.vue'
import Editor from '@/components/input/AsyncEditor'

import {clearEditorDraft, loadEditorDraft, saveEditorDraft} from '@/helpers/editorDraftStorage'
import {saveInTurn, textOnItsWay} from '@/helpers/saveInTurn'
import { isEditorContentEmpty } from '@/helpers/editorContentEmpty'
import {generateAttachmentUrl} from '@/helpers/attachments'
import type {Task as ITask} from '@/client/generated'
import {useUploadAttachmentsMutation} from '@/client/queries/attachments'
import {useUpdateTaskMutation} from '@/client/queries/taskMutations'

const props = defineProps<{
	modelValue: ITask,
	canWrite: boolean,
}>()

const emit = defineEmits<{
	'update:modelValue': [value: ITask]
}>()

const description = ref<string>('')
// Until the server has the text on the screen, also while it is on its way.
const hasChanges = ref(false)
watch(
	() => [props.modelValue.id, props.modelValue.description] as const,
	([id, value], previous) => {
		if (id === previous?.[0] && hasChanges.value) return
		description.value = value ?? ''
		hasChanges.value = false
	},
	{immediate: true},
)

const saved = ref(false)
const saving = ref(false)

const updateTask = useUpdateTaskMutation()

const {t} = useI18n({useScope: 'global'})

const changeTimeout = ref<ReturnType<typeof setTimeout> | null>(null)
const savedTimeout = ref<ReturnType<typeof setTimeout> | null>(null)
const dwellTimeout = ref<ReturnType<typeof setTimeout> | null>(null)

// Saves resolve faster than "Saving…" can be read, and aria-live coalesces it away, so hold it a floor.
const MIN_SAVING_DWELL = 500
const dwelling = ref(false)

watch(saving, isSaving => {
	if (!isSaving) {
		return
	}

	dwelling.value = true
	if (dwellTimeout.value !== null) {
		clearTimeout(dwellTimeout.value)
	}
	dwellTimeout.value = setTimeout(() => {
		dwelling.value = false
	}, MIN_SAVING_DWELL)
})

const saveState = computed(() => {
	if (saving.value || dwelling.value) {
		return 'saving'
	}

	if (saved.value) {
		return 'saved'
	}

	return ''
})

// Runs from when "Saved!" reaches the screen, not from the response the floor may have delayed.
watch(saveState, state => {
	if (savedTimeout.value !== null) {
		clearTimeout(savedTimeout.value)
	}

	if (state !== 'saved') {
		return
	}

	savedTimeout.value = setTimeout(() => {
		saved.value = false
	}, 2000)
})

const saveStateAnnouncement = computed(() => {
	if (saveState.value === 'saving') {
		return t('misc.saving')
	}

	if (saveState.value === 'saved') {
		return t('misc.saved')
	}

	return ''
})

const descriptionStorageKey = computed(() => `task-description-${props.modelValue.id}`)

const isEmpty = computed(() => isEditorContentEmpty(description.value))

function cancelDelayedSave() {
	if (changeTimeout.value !== null) {
		clearTimeout(changeTimeout.value)
	}
}

async function saveWithDelay() {
	cancelDelayedSave()
	saved.value = false
	if (description.value === props.modelValue.description && textOnItsWay(descriptionStorageKey.value) === undefined) {
		hasChanges.value = false
		clearEditorDraft(descriptionStorageKey.value)
		return
	}

	hasChanges.value = true
	changeTimeout.value = setTimeout(async () => {
		await save()
	}, 5000)
}

onBeforeUnmount(async () => {
	await save() // Save before unmounting to handle modal race condition
	if (savedTimeout.value !== null) {
		clearTimeout(savedTimeout.value)
	}
	if (dwellTimeout.value !== null) {
		clearTimeout(dwellTimeout.value)
	}
})

onBeforeRouteLeave(() => save())

// Escape goes back to the text the server has, or is about to have.
function discard() {
	cancelDelayedSave()
	const onItsWay = textOnItsWay(descriptionStorageKey.value)
	description.value = onItsWay ?? props.modelValue.description ?? ''
	hasChanges.value = onItsWay !== undefined
	if (onItsWay === undefined) {
		clearEditorDraft(descriptionStorageKey.value, description.value)
	} else if (loadEditorDraft(descriptionStorageKey.value) === null) {
		// That save can still fail.
		saveEditorDraft(descriptionStorageKey.value, onItsWay)
	}
}

async function save() {
	cancelDelayedSave()
	const id = props.modelValue.id!
	const text = description.value
	const storageKey = descriptionStorageKey.value
	if (!hasChanges.value || textOnItsWay(storageKey) === text) {
		return
	}

	saved.value = false
	saving.value = true

	try {
		await saveInTurn(storageKey, text, async signal => {
			const updated = await updateTask.mutateAsync({
				id,
				description: text,
				signal,
			})
			clearEditorDraft(storageKey, text)
			if (props.modelValue.id !== id) return
			if (description.value === text) {
				hasChanges.value = false
				description.value = updated.description ?? text
			}
			emit('update:modelValue', updated)
		})

		// Not while newer words are waiting for their own save.
		saved.value = !hasChanges.value
	} catch (error) {
		// If the task was deleted (404), silently skip saving
		if ((error as {status?: number} | null)?.status === 404) {
			hasChanges.value = false
			return
		}
		// Re-throw other errors
		throw error
	} finally {
		saving.value = false
	}
}

// the editor toasts the rejection itself, a mutation toast would duplicate it
const uploadAttachments = useUploadAttachmentsMutation(() => false)

function uploadCallback(files: File[] | FileList): Promise<string[]> {
	const taskId = props.modelValue.id!
	return Promise.all(Array.from(files).map(async file => {
		const result = await uploadAttachments.mutateAsync({
			taskId,
			files: [file],
		})
		const [uploaded] = result.success ?? []
		// forwarded verbatim: the editor's toast translates the error code, which a rewrapped message would lose
		if (uploaded?.id === undefined) throw result.errors?.[0] ?? new Error('Attachment upload returned no file')
		return generateAttachmentUrl(taskId, uploaded.id)
	}))
}
</script>

<style lang="scss" scoped>
.tiptap__task-description {
	// The exact amount of pixels we need to make the description icon align with the buttons and the form inside the editor.
	// The icon is not exactly the same length on all sides so we need to hack our way around it.
	margin-inline-start: 4px;
}
</style>
