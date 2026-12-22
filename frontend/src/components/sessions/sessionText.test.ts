import {describe, expect, it} from 'vitest'

import {overlappingIds, webLink} from './sessionText'

describe('active session overlaps', () => {
	const first = {id: 1, state: 'active' as const, repo: 'sample', paths: ['src/menu']}

	it.each(['src/menu', 'src', 'src/menu/index.ts', '*', ''])('marks both sides for %s', path => {
		expect(overlappingIds([first, {...first, id: 2, paths: path ? [path] : []}])).toEqual(new Set([1, 2]))
	})

	it('ignores siblings, other repos and finished sessions', () => {
		expect(overlappingIds([
			first, {...first, id: 2, paths: ['src/menus']}, {...first, id: 3, repo: 'other'},
			{...first, id: 4, state: 'ended'}, {...first, id: 5, state: 'lapsed'},
		]).size).toBe(0)
	})
})

it('links only to web URLs', () => {
	for (const url of ['javascript:alert(1)', '//example.org', 'https://', 'file:///tmp', undefined]) {
		expect(webLink(url)).toBeUndefined()
	}
	expect(webLink('https://example.org/')).toBe('https://example.org/')
})
