import {describe, expect, it} from 'vitest'

import {goneFrom} from './goneFrom'

describe('goneFrom', () => {
	it.each([
		['typed on', '<p>one two and more</p>', '<p>one tw</p>', ''],
		['a word put in between', '<p>one new two</p>', '<p>one two</p>', ''],
		['replaced', '<p>else</p>', '<p>one two</p>', '<p>one two</p>'],
		['one block of two is gone', '<p>one</p><p>three</p>', '<p>one</p><p>two</p>', '<p>two</p>'],
		['the end of one item and the start of the next', '<ul><li><p>a</p></li><li><p>b</p></li></ul>', '<p>ab</p>', '<p>ab</p>'],
		['a list', '<p>x</p>', '<ul><li><p>a</p></li><li><p>b</p></li></ul>', '<ul><li><p>a</p></li><li><p>b</p></li></ul>'],
		['a picture', '<p>x</p>', '<p><img src="a.png"></p>', '<p><img src="a.png"></p>'],
		['the same picture', '<p>x <img src="a.png"></p>', '<p><img src="a.png"></p>', ''],
	])('%s', (_what, shown, older, gone) => {
		expect(goneFrom(shown, older)).toBe(gone)
	})
})
