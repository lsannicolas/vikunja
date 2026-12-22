import {computed, ref, toValue, watch, type MaybeRefOrGetter} from 'vue'
import {useQuery, useQueryClient} from '@tanstack/vue-query'
import {klona} from 'klona/lite'
import {kanbanQuery, type BucketResponse} from '@/client/queries/kanban'
import {AGENT_POLL} from '@/client/queries/leases'
import type {TaskFilterParams} from '@/client/queries/tasks'

export function useKanban(
	project: MaybeRefOrGetter<number>,
	view: MaybeRefOrGetter<number>,
	params: MaybeRefOrGetter<TaskFilterParams>,
	// Fork: the Work and lease boards read themselves again while open, as agents move their cards (docs/work.md).
	agentBoard: MaybeRefOrGetter<boolean> = false,
) {
	const queryClient = useQueryClient()
	const query = useQuery(computed(() => {
		const options = kanbanQuery(toValue(project), toValue(view), toValue(params))
		return {
			...options,
			...(toValue(agentBoard) ? AGENT_POLL : {}),
			// Fork: ProjectKanban says a failed first load in place, so only a failed refresh toasts.
			meta: {handlesError: () => queryClient.getQueryData(options.queryKey) === undefined},
		}
	}))
	const dragBuckets = ref<BucketResponse[] | null>(null)
	const buckets = computed(() => dragBuckets.value ?? query.data.value?.buckets ?? [])
	function startDrag() { dragBuckets.value = klona(query.data.value?.buckets ?? []) }
	function endDrag() { dragBuckets.value = null }
	watch([() => toValue(project), () => toValue(view), () => toValue(params)], endDrag)
	return {...query, buckets, dragBuckets, startDrag, endDrag}
}
