import {describe, expect, it} from 'vitest'

import {bothTexts} from './bothTexts'

describe('bothTexts', () => {
	it.each([
		['puts two versions of a line below each other', '<p>one phone</p>', '<p>one laptop</p>', '<p>one phone</p><p>one laptop</p>'],
		[
			'has the lines both start and end with once',
			'<p>a</p><p>phone</p><p>z</p>',
			'<p>a</p><p>laptop</p><p>z</p>',
			'<p>a</p><p>phone</p><p>laptop</p><p>z</p>',
		],
		['keeps a line only one of them has', '<p>a</p><p>phone</p>', '<p>a</p>', '<p>a</p><p>phone</p>'],
		['keeps a line that is there twice', '<p>a</p><p>a</p>', '<p>a</p>', '<p>a</p><p>a</p>'],
		[
			'joins two versions of a list item by item',
			'<ul><li><p>a</p></li><li><p>phone</p></li></ul>',
			'<ul><li><p>a</p></li><li><p>laptop</p></li></ul>',
			'<ul><li><p>a</p></li><li><p>phone</p></li><li><p>laptop</p></li></ul>',
		],
		[
			'joins the lists when a line was typed below one of them',
			'<ul><li>a</li><li>phone</li></ul>',
			'<ul><li>a</li></ul><p>laptop</p>',
			'<ul><li>a</li><li>phone</li></ul><p>laptop</p>',
		],
		['leaves different lists apart', '<ul><li>a</li></ul>', '<ol><li>a</li></ol>', '<ul><li>a</li></ul><ol><li>a</li></ol>'],
		['works with an empty text', '', '<p>laptop</p>', '<p>laptop</p>'],
		['works with plain text', 'phone', '<p>laptop</p>', 'phone<p>laptop</p>'],
	])('%s', (_name, theirs, mine, both) => {
		expect(bothTexts(theirs, mine)).toBe(both)
	})
})
