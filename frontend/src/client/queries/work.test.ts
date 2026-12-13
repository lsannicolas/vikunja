import {describe, expect, it} from 'vitest'

import {ApiError} from '@/client/problem'
import {moveFailure} from './work'

const refused = (holder: string) => new ApiError({
	status: 409, code: 90001, detail: 'The work item is claimed.', details: {reason: 'claimed', holder},
})

describe('a refused move', () => {
	it('names who holds the claim in words, without the dot', () => {
		expect(moveFailure('SL-12', 'Done', refused('T3 · Fleet block sweep'), false))
			.toBe('SL-12 is claimed by T3 (Fleet block sweep), so it did not move. Release the claim to move it.')
		expect(moveFailure('SL-12', 'Done', refused('T3 thread'), false))
			.toBe('SL-12 is claimed by T3 thread, so it did not move. Release the claim to move it.')
	})

	it('says what is true after a release when only the move failed', () => {
		expect(moveFailure('SL-12', 'Done', new Error('Bucket is full'), true))
			.toBe('SL-12 was released and is back in Ready, but moving it to Done did not go through: Bucket is full')
	})
})
