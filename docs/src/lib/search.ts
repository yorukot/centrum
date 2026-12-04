// Search, in the browser: runs the dialog in Search.astro over the index at
// /search.json (src/pages/search.json.ts), with MiniSearch. The index loads
// when the dialog first opens.
import MiniSearch, { type SearchResult } from 'minisearch';
import type { SearchRecord } from '../pages/search.json';

const dialog = document.getElementById('search') as HTMLDialogElement;
const input = document.getElementById('search-input') as HTMLInputElement;
const results = document.getElementById('search-results')!;
const empty = document.getElementById('search-empty')!;

// Results show at most this many pages, and sections of each.
const maxPages = 8;
const maxSections = 3;

let index: Promise<MiniSearch<SearchRecord>> | undefined;
let options: HTMLAnchorElement[] = [];
let active = -1;

async function loadIndex(): Promise<MiniSearch<SearchRecord>> {
	const response = await fetch('/search.json');
	if (!response.ok) throw new Error(`Couldn't load the search index: ${response.status}`);
	const search = new MiniSearch<SearchRecord>({
		fields: ['page', 'heading', 'text'],
		storeFields: ['page', 'group', 'heading', 'text'],
		searchOptions: {
			boost: { page: 3, heading: 2 },
			prefix: true,
			fuzzy: 0.2,
			combineWith: 'AND'
		}
	});
	search.addAll(await response.json());
	return search;
}

// The words MiniSearch matched, where each starts a word.
function termPattern(terms: string[]): RegExp {
	const escaped = terms.map((term) => term.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));
	return new RegExp(`(?<![\\p{L}\\p{N}])(?:${escaped.join('|')})`, 'giu');
}

// Text with its matches in <mark>.
function highlight(text: string, pattern: RegExp): Node[] {
	const nodes: Node[] = [];
	let last = 0;
	for (const match of text.matchAll(pattern)) {
		nodes.push(document.createTextNode(text.slice(last, match.index)));
		const mark = document.createElement('mark');
		mark.textContent = match[0];
		nodes.push(mark);
		last = match.index + match[0].length;
	}
	nodes.push(document.createTextNode(text.slice(last)));
	return nodes;
}

// About 140 characters of the text, in whole words, from a little before its
// first match.
function excerpt(text: string, pattern: RegExp): string {
	const start = text.lastIndexOf(' ', text.search(pattern) - 40) + 1;
	const space = text.indexOf(' ', start + 140);
	const end = space === -1 ? text.length : space;
	return `${start > 0 ? '…' : ''}${text.slice(start, end)}${end < text.length ? '…' : ''}`;
}

function option(href: string, title: Node[], aside: string | null, text: string, pattern: RegExp) {
	const link = document.createElement('a');
	link.href = href;
	link.id = `search-option-${options.length}`;
	link.setAttribute('role', 'option');
	link.setAttribute('aria-selected', 'false');
	link.className =
		'flex flex-col gap-1 rounded-md px-3 py-2 hover:bg-surface-hover aria-selected:bg-surface-active';

	const line = document.createElement('span');
	line.className = 'flex items-baseline gap-2';
	const name = document.createElement('span');
	name.className = 'min-w-0 flex-1 truncate text-base text-fg';
	name.append(...title);
	line.append(name);
	if (aside) {
		const group = document.createElement('span');
		group.className = 'shrink-0 text-xs text-faint';
		group.textContent = aside;
		line.append(group);
	}
	link.append(line);

	if (text) {
		const snippet = document.createElement('span');
		snippet.className = 'line-clamp-2 text-xs text-muted';
		snippet.append(...highlight(excerpt(text, pattern), pattern));
		link.append(snippet);
	}
	options.push(link);
	return link;
}

function setActive(i: number) {
	options[active]?.setAttribute('aria-selected', 'false');
	active = i;
	options[i].setAttribute('aria-selected', 'true');
	input.setAttribute('aria-activedescendant', options[i].id);
	options[i].scrollIntoView({ block: 'nearest' });
}

// Each page that matched, under its title, with its sections that matched.
async function render() {
	const query = input.value.trim();
	const found = query ? (await (index ??= loadIndex())).search(query) : [];

	const pages = new Map<string, SearchResult[]>();
	for (const result of found) {
		const href = result.id.split('#')[0];
		const sections = pages.get(href) ?? [];
		if (!pages.has(href) && pages.size === maxPages) continue;
		if (sections.length < maxSections) pages.set(href, [...sections, result]);
	}

	options = [];
	active = -1;
	const groups = [...pages].map(([href, sections]) => {
		const group = document.createElement('div');
		group.setAttribute('role', 'group');
		group.setAttribute('aria-label', sections[0].page);
		const pattern = termPattern(sections.flatMap((section) => section.terms));
		const intro = sections.find((section) => section.heading === null);
		group.append(
			option(
				href,
				highlight(sections[0].page, pattern),
				sections[0].group,
				intro?.text ?? '',
				pattern
			)
		);
		for (const section of sections.filter((section) => section.heading !== null)) {
			const link = option(
				section.id,
				highlight(section.heading, pattern),
				null,
				section.text,
				pattern
			);
			link.classList.add('ml-4');
			group.append(link);
		}
		return group;
	});

	results.replaceChildren(...groups);
	results.hidden = options.length === 0;
	empty.hidden = query === '' || options.length > 0;
	empty.textContent = `No results for “${query}”`;
	input.setAttribute('aria-expanded', String(options.length > 0));
	if (options.length > 0) setActive(0);
	else input.removeAttribute('aria-activedescendant');
}

function open() {
	if (dialog.open) return;
	dialog.showModal();
	input.select();
	void render();
}

input.addEventListener('input', () => void render());
input.addEventListener('keydown', (event) => {
	if (options.length === 0) return;
	if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
		event.preventDefault();
		const step = event.key === 'ArrowDown' ? 1 : -1;
		setActive((active + step + options.length) % options.length);
	} else if (event.key === 'Enter') {
		event.preventDefault();
		options[active].click();
	}
});

// Following a result closes the dialog, also when the result is on this page.
results.addEventListener('click', (event) => {
	if (event.target instanceof Element && event.target.closest('a')) dialog.close();
});

// closedby="any" closes the dialog on a click outside it; this does the same
// where closedby isn't supported yet, as in Safari.
if (!('closedBy' in HTMLDialogElement.prototype)) {
	dialog.addEventListener('click', (event) => {
		if (event.target === dialog) dialog.close();
	});
}

document.getElementById('search-open')!.addEventListener('click', open);
document.addEventListener('keydown', (event) => {
	const target = event.target as HTMLElement;
	const typing =
		target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName);
	if ((event.key === 'k' && (event.metaKey || event.ctrlKey)) || (event.key === '/' && !typing)) {
		event.preventDefault();
		open();
	}
});

if (/Mac|iPhone|iPad/.test(navigator.userAgent)) {
	document.getElementById('search-shortcut')!.textContent = '⌘K';
}
