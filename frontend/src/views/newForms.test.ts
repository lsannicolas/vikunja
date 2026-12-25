import {beforeEach, describe, expect, it, vi} from 'vitest'
import {flushPromises, shallowMount} from '@vue/test-utils'
import {createPinia} from 'pinia'
import {QueryClient, VueQueryPlugin} from '@tanstack/vue-query'
import type {Component} from 'vue'

const sdk = vi.hoisted(() => ({
	labelsCreate: vi.fn(),
	projectsCreate: vi.fn(),
	teamsCreate: vi.fn(),
	filtersCreate: vi.fn(),
	projectsList: vi.fn(async () => ({data: {items: []}})),
}))
vi.mock('@/client/generated', () => sdk)
vi.mock('@/message', () => ({error: vi.fn(), success: vi.fn()}))
vi.mock('vue-router', async importOriginal => ({
	...await importOriginal<typeof import('vue-router')>(),
	useRouter: () => ({push: vi.fn(async () => {})}),
}))
vi.mock('@/composables/useGoBack', () => ({useGoBack: () => vi.fn()}))
vi.mock('@/composables/useProjects', () => ({useProjects: () => ({projects: {}, hasProjects: false})}))
vi.mock('@/composables/useSavedFilter', () => ({
	useSavedFilterDraft: () => ({
		filter: {value: {}},
		titleValid: {value: true},
		markTitleTouched: vi.fn(),
		validate: () => ({title: 'New', filters: {}}),
	}),
}))
// Stubbing the async editor still fires its loader; TipTap then imports after teardown.
vi.mock('@/components/input/AsyncEditor', () => ({default: {name: 'Editor', render: () => null}}))
vi.mock('vue-i18n', async importOriginal => ({
	...await importOriginal<typeof import('vue-i18n')>(),
	useI18n: () => ({t: (key: string) => key}),
}))

import NewLabel from './labels/NewLabel.vue'
import NewProject from './project/NewProject.vue'
import NewTeam from './teams/NewTeam.vue'
import FilterNew from './filters/FilterNew.vue'

type Form = {
	label: {title: string}, project: {title: string}, team: {name: string},
	newLabel(): Promise<void>, createProject(): Promise<void>, createTeam(): Promise<void>, create(): Promise<void>,
}

function open(page: Component) {
	const wrapper = shallowMount(page, {
		global: {
			plugins: [createPinia(), [VueQueryPlugin, {queryClient: new QueryClient()}]],
			mocks: {$t: (key: string) => key},
			directives: {focus: () => {}},
		},
	})
	return wrapper.vm as unknown as Form
}

describe('the pages that make something new', () => {
	beforeEach(() => {
		for (const call of [sdk.labelsCreate, sdk.projectsCreate, sdk.teamsCreate, sdk.filtersCreate]) {
			call.mockReset().mockResolvedValue({data: {id: 7, title: 'New', name: 'New'}})
		}
	})

	it.each([
		{name: 'label', page: NewLabel, create: sdk.labelsCreate, save: async (form: Form) => { form.label.title = 'New'; await form.newLabel() }},
		{name: 'project', page: NewProject, create: sdk.projectsCreate, save: async (form: Form) => { form.project.title = 'New'; await form.createProject() }},
		{name: 'team', page: NewTeam, create: sdk.teamsCreate, save: async (form: Form) => { form.team.name = 'New'; await form.createTeam() }},
		{name: 'filter', page: FilterNew, create: sdk.filtersCreate, save: (form: Form) => form.create()},
	])('makes one $name when Save is tapped again while the page is leaving, but tries again after a failure', async ({page, create, save}) => {
		create.mockRejectedValueOnce(new Error('Failed to fetch'))
		const form = open(page)
		await save(form).catch(() => {})
		expect(create).toHaveBeenCalledTimes(1)

		await save(form)
		await save(form)
		await flushPromises()

		expect(create).toHaveBeenCalledTimes(2)
	})
})
