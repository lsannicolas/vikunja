const parse = (html: string) => new DOMParser()
	// Without a space the last word of a block and the first of the next one are one word.
	.parseFromString(html.replace(/<\/(p|li|h\d|pre|blockquote|td|th|tr)>|<br[^>]*>/g, ' $&'), 'text/html').body

const words = (text: string | null) => (text ?? '').split(/\s+/).filter(Boolean)

// A word that was typed on still counts, since a draft can end in the middle of one.
function holdsAll(shown: string[], wanted: string[]) {
	let at = 0
	return wanted.every(word => {
		while (at < shown.length && !shown[at].startsWith(word)) at++
		return at++ < shown.length
	})
}

/** The blocks of an older editor text whose words, in their order, or pictures are not in the shown one any more. */
export function goneFrom(shown: string, older: string): string {
	const shownBody = parse(shown)
	const shownWords = words(shownBody.textContent)
	const pictures = new Set([...shownBody.querySelectorAll('img')].map(image => image.outerHTML))
	return [...parse(older).children]
		.filter(block => !holdsAll(shownWords, words(block.textContent))
			|| [...block.querySelectorAll('img')].some(image => !pictures.has(image.outerHTML)))
		.map(block => block.outerHTML.replace(/ (?=<\/(p|li|h\d|pre|blockquote|td|th|tr)>|<br)/g, ''))
		.join('')
}
