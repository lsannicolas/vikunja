<template>
	<nav
		v-if="tasks.length"
		class="menu recent-tasks"
		:aria-label="$t('navigation.recent')"
	>
		<h2>{{ $t('navigation.recent') }}</h2>
		<menu class="menu-list">
			<li
				v-for="{id, task} in tasks"
				:key="id"
				:aria-hidden="!task"
			>
				<RouterLink
					v-if="task"
					:to="{name: 'task.detail', params: {id: task.id}}"
					:title="task.title"
				>
					<bdi>{{ getTaskIdentifier(task) }}</bdi>
					<bdi>{{ task.title }}</bdi>
				</RouterLink>
			</li>
		</menu>
	</nav>
</template>

<script setup lang="ts">
import {computed, watch} from 'vue'
import {useQueries, useQueryClient} from '@tanstack/vue-query'
import {taskKeys, taskQuery} from '@/client/queries/tasks'
import {getTaskIdentifier} from '@/helpers/task'
import {useRecentTasksStore} from '@/stores/recentTasks'
import {taskLoadErrorAction} from '@/views/tasks/taskDetailError'

const recent = useRecentTasksStore()
const client = useQueryClient()
const results = useQueries({
	queries: computed(() => recent.ids.map(id => ({
		...taskQuery(id),
		meta: {handlesError: true},
		retry: false,
		refetchOnWindowFocus: 'always' as const,
		refetchOnMount: 'always' as const,
	}))),
})
const tasks = computed(() => results.value.flatMap((result, index) =>
	result.isError ? [] : [{id: recent.ids[index], task: result.data}],
))

watch(results, queries => {
	if (!queries.some(query => query.isError)) return
	// Match by key, since a visit in another tab may have reordered the list.
	for (const id of recent.ids) {
		const error = client.getQueryState(taskKeys.detail(id))?.error
		if (error && ['notFound', 'inTrash', 'projectInTrash'].includes(taskLoadErrorAction(error).action)) {
			recent.forget(id)
		}
	}
}, {immediate: true})
</script>

<style scoped lang="scss">
.recent-tasks {
	h2 {
		margin-inline: 2rem 1rem;
		color: var(--muted);
		font-size: var(--fs-meta);
	}

	li,
	.menu-list li > a {
		min-block-size: 44px;
	}

	.menu-list li > a {
		padding-block: 6px;
		padding-inline: 2rem 1rem; // Starts where the icons of the menu above start.
		gap: var(--sp-2);
	}

	bdi {
		overflow: hidden;
		white-space: nowrap;
		text-overflow: ellipsis;
	}

	bdi:first-child {
		flex: none;
		max-inline-size: 40%;
		color: var(--muted);
		font-size: var(--fs-meta);
	}
}
</style>
