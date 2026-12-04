// The search index: one record for each section of each page, which
// src/lib/search.ts searches in the browser. The dev server builds it on each
// request, and the build writes it to dist/search.json, so search works the
// same in both.
import type { APIRoute } from 'astro';
import { getCollection } from 'astro:content';
import { docGroup, docHref } from '../lib/nav';

export interface SearchRecord {
	/** The section's URL: the page's, with the heading's anchor. */
	id: string;
	page: string;
	/** The page's group in the sidebar; null for the pages at the top. */
	group: string | null;
	/** The section's heading; null for the part of the page before its first. */
	heading: string | null;
	text: string;
}

const entities: Record<string, string> = { amp: '&', lt: '<', gt: '>', quot: '"', apos: "'" };

// Rendered HTML as plain text. Diagrams go first: their source isn't prose.
// Blocks and cells end in a space; inline tags such as <code> leave none, so
// "<code>stone</code>," stays "stone,".
function plainText(html: string): string {
	return html
		.replace(/<pre><code class="language-mermaid">.*?<\/pre>/gs, ' ')
		.replace(/<\/(?:p|li|h\d|t[dh]|pre|blockquote)>|<br\s*\/?>/g, ' ')
		.replace(/<[^>]+>/g, '')
		.replace(/&(#x[\da-f]+|#\d+|[a-z]+);/gi, (entity, name: string) => {
			if (name.startsWith('#x') || name.startsWith('#X'))
				return String.fromCodePoint(parseInt(name.slice(2), 16));
			if (name.startsWith('#')) return String.fromCodePoint(Number(name.slice(1)));
			return entities[name] ?? entity;
		})
		.replace(/\s+/g, ' ')
		.trim();
}

export const GET: APIRoute = async () => {
	const records: SearchRecord[] = [];
	for (const doc of await getCollection('docs')) {
		const href = docHref(doc);
		const { title, description, code = [] } = doc.data;
		// The glob loader renders every Markdown entry. Each section starts at an
		// h2 or h3; the part before the first is the page's own, with its
		// description and the code it explains.
		const [intro, ...sections] = doc.rendered!.html.split(/(?=<h[23][ >])/);
		records.push({
			id: href,
			page: title,
			group: docGroup(doc),
			heading: null,
			text: `${plainText(`${description ?? ''} ${intro}`)} ${code.join(' ')}`.trim()
		});
		for (const section of sections) {
			const [tag, id, heading] = /^<h[23] id="([^"]+)"[^>]*>(.*?)<\/h[23]>/s.exec(section)!;
			records.push({
				id: `${href}#${id}`,
				page: title,
				group: docGroup(doc),
				heading: plainText(heading),
				text: plainText(section.slice(tag.length))
			});
		}
	}
	return Response.json(records);
};
