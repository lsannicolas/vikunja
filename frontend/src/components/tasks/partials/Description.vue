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
		<div
			v-if="newerText !== null"
			ref="conflictRef"
			class="description-conflict d-print-none"
		>
			<Message
				variant="warning"
				role="alert"
			>
				<p>{{ $t('task.description.changedElsewhere') }}</p>
				<h3 class="description-conflict__label">
					{{ $t('task.description.savedText') }}
				</h3>
				<p v-if="isEditorContentEmpty(newerText)">
					{{ $t('task.description.savedTextEmpty') }}
				</p>
				<Editor
					v-else
					:model-value="newerText"
					:is-edit-enabled="false"
				/>
				<div class="description-conflict__actions">
					<XButton
						:shadow="false"
						@click="settle(shown => bothTexts(shown, description))"
					>
						{{ $t('task.description.keepBoth') }}
					</XButton>
					<XButton
						variant="secondary"
						:shadow="false"
						@click="settle(() => description)"
					>
						{{ $t('task.description.keepMine') }}
					</XButton>
					<XButton
						variant="secondary"
						:shadow="false"
						@click="keepSaved"
					>
						{{ $t('task.description.keepSaved') }}
					</XButton>
				</div>
			</Message>
			<h3 class="description-conflict__label">
				{{ $t('task.description.yourText') }}
			</h3>
		</div>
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
import {ref, computed, nextTick, watch, onBeforeUnmount, useTemplateRef} from 'vue'
import {onBeforeRouteLeave} from 'vue-router'
import {useI18n} from 'vue-i18n'
import {useQueryClient} from '@tanstack/vue-query'

import CustomTransition from '@/components/misc/CustomTransition.vue'
import Message from '@/components/misc/Message.vue'
import Editor from '@/components/input/AsyncEditor'

import {
	clearEditorDraft,
	deleteDraftsOfUnknownPeople,
	loadEditorDraft,
	loadEditorDraftBase,
	saveEditorDraft,
	saveEditorDraftBase,
} from '@/helpers/editorDraftStorage'
import {bothTexts} from '@/helpers/bothTexts'
import {scrollIntoView} from '@/helpers/scrollIntoView'
import {error} from '@/message'
import {saveInTurn, textOnItsWay} from '@/helpers/saveInTurn'
import { isEditorContentEmpty } from '@/helpers/editorContentEmpty'
import {generateAttachmentUrl} from '@/helpers/attachments'
import type {Task as ITask} from '@/client/generated'
import {useUploadAttachmentsMutation} from '@/client/queries/attachments'
import {newerDescriptionFromError} from '@/client/queries/taskConflict'
import {useUpdateTaskMutation} from '@/client/queries/taskMutations'
import {taskKeys} from '@/client/queries/tasks'
import {useAuthStore} from '@/stores/auth'

const props = defineProps<{
	modelValue: ITask,
	canWrite: boolean,
}>()

const emit = defineEmits<{
	'update:modelValue': [value: ITask]
}>()

const authStore = useAuthStore()
const queryClient = useQueryClient()

const description = ref<string>('')
// Until the server has the text on the screen, also while it is on its way.
const hasChanges = ref(false)
const descriptionStorageKey = computed(() => `task-description-${authStore.identityKey}-${props.modelValue.id}`)
deleteDraftsOfUnknownPeople()

// The newest text known to be stored.
let stored = ''
// The stored text that the one in the box grew from. A save names it, so that it never lands on a newer one.
let base = ''
// Sent from this box and never answered. The server may hold one of them, and then it is no news.
const unanswered = new Set<string>()
// What another device or an agent stored during this edit. Nothing is sent until the person has chosen.
const newerText = ref<string | null>(null)
const conflictRef = useTemplateRef<HTMLElement>('conflictRef')

function showNewerText(text: string) {
	stored = text
	newerText.value = text
	nextTick(() => scrollIntoView(conflictRef.value))
}

function takeInStoredText(text: string) {
	stored = text
	if (hasChanges.value) return
	base = text
	description.value = text

	const key = descriptionStorageKey.value
	const draft = loadEditorDraft(key)
	const draftBase = loadEditorDraftBase(key)
	const isOld = draft !== null && draft !== text && draftBase !== null && draftBase !== text
	if (!isOld || !props.canWrite || textOnItsWay(key) !== undefined) return
	// Typed on an older text and never saved. Bringing it back alone would drop what is new since.
	description.value = draft
	base = draftBase
	hasChanges.value = true
	showNewerText(text)
}

watch(
	() => [props.modelValue.id, props.modelValue.description] as const,
	([id, value], previous) => {
		if (id !== previous?.[0]) {
			hasChanges.value = false
			newerText.value = null
			unanswered.clear()
		}
		takeInStoredText(value ?? '')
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

const isEmpty = computed(() => isEditorContentEmpty(description.value))

function cancelDelayedSave() {
	if (changeTimeout.value !== null) {
		clearTimeout(changeTimeout.value)
	}
}

async function saveWithDelay() {
	cancelDelayedSave()
	saved.value = false
	// The editor keeps the draft meanwhile.
	if (newerText.value !== null) return

	const isBack = description.value === base || description.value === stored
	if (isBack && unanswered.size === 0 && textOnItsWay(descriptionStorageKey.value) === undefined) {
		hasChanges.value = false
		clearEditorDraft(descriptionStorageKey.value)
		takeInStoredText(stored)
		return
	}

	hasChanges.value = true
	saveEditorDraftBase(descriptionStorageKey.value, base)
	changeTimeout.value = setTimeout(async () => {
		await save()
	}, 5000)
}

let left = false
onBeforeUnmount(async () => {
	left = true
	await save() // Save before unmounting to handle modal race condition
	if (savedTimeout.value !== null) {
		clearTimeout(savedTimeout.value)
	}
	if (dwellTimeout.value !== null) {
		clearTimeout(dwellTimeout.value)
	}
})

onBeforeRouteLeave(async () => {
	const hasSeenBoth = newerText.value !== null
	await save()
	// Stays once to show both texts. After that the draft keeps what was typed.
	return hasSeenBoth || newerText.value === null
})

// Escape goes back to the text the server has, or is about to have.
function discard() {
	cancelDelayedSave()
	if (newerText.value !== null) {
		// The message came up while typing, so Escape is no choice between the two. The editor has dropped the draft.
		saveEditorDraft(descriptionStorageKey.value, description.value)
		return
	}
	const onItsWay = textOnItsWay(descriptionStorageKey.value)
	description.value = onItsWay ?? stored
	hasChanges.value = onItsWay !== undefined
	if (onItsWay === undefined) {
		base = stored
		unanswered.clear()
		clearEditorDraft(descriptionStorageKey.value, description.value)
	} else if (loadEditorDraft(descriptionStorageKey.value) === null) {
		// That save can still fail.
		saveEditorDraft(descriptionStorageKey.value, onItsWay)
	}
}

function takeStored() {
	base = stored
	newerText.value = null
	description.value = stored
	hasChanges.value = false
	unanswered.clear()
	clearEditorDraft(descriptionStorageKey.value)
}

// Sends nothing, so it can take what is stored by now, also when that is newer than the text on the screen.
function keepSaved() {
	takeStored()
	return queryClient.invalidateQueries({queryKey: [...taskKeys.details, props.modelValue.id]})
}

// The person takes a text made with the stored one on the screen.
function settle(choose: (shown: string) => string) {
	const shown = newerText.value
	if (shown === null) return
	// The task was loaded again behind the message. Nobody has seen that text yet, so it is not theirs to replace.
	if (shown !== stored) {
		showNewerText(stored)
		return
	}
	const text = choose(shown)
	if (text === stored) {
		takeStored()
		return
	}
	base = shown
	newerText.value = null
	description.value = text
	saveEditorDraft(descriptionStorageKey.value, text)
	saveEditorDraftBase(descriptionStorageKey.value, base)
	return save()
}

async function send(id: number, text: string, signal: AbortSignal) {
	for (;;) {
		unanswered.add(text)
		try {
			return await updateTask.mutateAsync({
				id,
				description: text,
				description_base: base,
				signal,
			})
		} catch (cause) {
			const newer = newerDescriptionFromError(cause)
			if (newer === undefined) throw cause
			unanswered.delete(text)
			// Our own save whose answer got lost, and this text grew from it.
			if (!unanswered.delete(newer)) throw cause
			base = newer
		}
	}
}

async function save() {
	cancelDelayedSave()
	const id = props.modelValue.id!
	const text = description.value
	const storageKey = descriptionStorageKey.value
	if (!hasChanges.value || newerText.value !== null || textOnItsWay(storageKey) === text) {
		return
	}

	saved.value = false
	saving.value = true

	try {
		await saveInTurn(storageKey, text, async signal => {
			const updated = await send(id, text, signal)
			clearEditorDraft(storageKey, text)
			if (props.modelValue.id !== id) return
			unanswered.clear()
			base = stored = updated.description ?? text
			if (description.value === text) {
				hasChanges.value = false
				description.value = stored
			} else {
				saveEditorDraftBase(storageKey, base)
			}
			emit('update:modelValue', updated)
		})

		// Not while newer words are waiting for their own save.
		saved.value = !hasChanges.value
	} catch (cause) {
		// If the task was deleted (404), silently skip saving
		if ((cause as {status?: number} | null)?.status === 404) {
			hasChanges.value = false
			return
		}
		const newer = newerDescriptionFromError(cause)
		if (newer !== undefined) {
			// Nobody sees this box any more. The draft shows both texts when the task is opened again.
			if (left) error({message: t('task.description.changedElsewhereLeft')})
			else if (props.modelValue.id === id) showNewerText(newer)
			return
		}
		// Re-throw other errors
		throw cause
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

.description-conflict {
	margin-block-end: .5rem;
}

.description-conflict__label {
	margin-block: .75rem .25rem;
	font-size: 1rem;
	font-weight: 700;
}

.description-conflict__actions {
	display: flex;
	flex-wrap: wrap;
	gap: .5rem;
	margin-block-start: .75rem;
}
</style>
