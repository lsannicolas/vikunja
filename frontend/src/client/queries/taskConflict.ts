import {ApiError} from '@/client/problem'

const ERROR_CODE_TASK_DESCRIPTION_CHANGED = 4043

/** The stored description when the server refused a save because its edit started from another one. */
export function newerDescriptionFromError(cause: unknown): string | undefined {
	if (!(cause instanceof ApiError) || cause.code !== ERROR_CODE_TASK_DESCRIPTION_CHANGED) return undefined
	return (cause.details as {description: string}).description
}
