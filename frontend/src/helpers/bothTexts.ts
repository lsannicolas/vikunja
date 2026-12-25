const isList = (node: Node): node is Element => node instanceof HTMLUListElement || node instanceof HTMLOListElement

const sameTag = (a: Node, b: Node) => isList(a) && isList(b) && a.cloneNode().isEqualNode(b.cloneNode())

function join(theirs: Node[], mine: Node[]): Node[] {
	let start = 0
	while (start < Math.min(theirs.length, mine.length) && theirs[start].isEqualNode(mine[start])) start++
	let end = 0
	while (
		end < Math.min(theirs.length, mine.length) - start
		&& theirs[theirs.length - 1 - end].isEqualNode(mine[mine.length - 1 - end])
	) end++

	let theirPart = theirs.slice(start, theirs.length - end)
	let myPart = mine.slice(start, mine.length - end)
	if (theirPart.length && myPart.length && sameTag(theirPart[0], myPart[0])) {
		const list = theirPart[0].cloneNode()
		join([...theirPart[0].childNodes], [...myPart[0].childNodes]).forEach(item => list.appendChild(item.cloneNode(true)))
		theirPart = [list, ...theirPart.slice(1)]
		myPart = myPart.slice(1)
	}
	return [
		...theirs.slice(0, start),
		...theirPart,
		...myPart,
		...theirs.slice(theirs.length - end),
	]
}

/**
 * Two versions of an editor text in one, theirs first. The blocks and list items both start or end with come once.
 * Everything else of both stays, so nothing is ever left out.
 */
export function bothTexts(theirs: string, mine: string): string {
	const parse = (html: string) => [...new DOMParser().parseFromString(html, 'text/html').body.childNodes]
	const both = document.implementation.createHTMLDocument().createElement('div')
	join(parse(theirs), parse(mine)).forEach(node => both.appendChild(node.cloneNode(true)))
	return both.innerHTML
}
