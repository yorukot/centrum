import { getCollection, type CollectionEntry } from 'astro:content';
import type { IconName } from './icon-svg';

export type Doc = CollectionEntry<'docs'>;

/** A group of pages in the sidebar: one folder of src/content/docs. */
export interface NavGroup {
	folder: string;
	label: string;
	icon: IconName;
	docs: Doc[];
}

/** The sidebar: the pages at the top, each with its icon, then the groups. */
export interface Nav {
	top: { doc: Doc; icon: IconName }[];
	groups: NavGroup[];
}

// Each folder's group: its name, in sentence case, and its Lucide icon. A new
// folder needs a line here.
const folders: Record<string, { label: string; icon: IconName }> = {
	agents: { label: 'Agents', icon: 'bot' },
	api: { label: 'API', icon: 'code' },
	database: { label: 'Database', icon: 'database' },
	deployment: { label: 'Deployment', icon: 'rocket' },
	design: { label: 'Design', icon: 'palette' },
	product: { label: 'Product', icon: 'layout-dashboard' },
	server: { label: 'Server', icon: 'server' }
};

function folderGroup(folder: string): { label: string; icon: IconName } {
	if (!(folder in folders)) {
		throw new Error(`src/content/docs/${folder}/ needs its name and icon in src/lib/nav.ts`);
	}
	return folders[folder];
}

/** The page's URL. index.md is the home page. */
export function docHref(doc: Doc): string {
	return doc.id === 'index' ? '/' : `/${doc.id}/`;
}

/** The page's top folder; null for the pages at the top. */
function docFolder(doc: Doc): string | null {
	return doc.id.includes('/') ? doc.id.split('/')[0] : null;
}

/** The name of the page's group in the sidebar; null for the pages at the top. */
export function docGroup(doc: Doc): string | null {
	const folder = docFolder(doc);
	return folder === null ? null : folderGroup(folder).label;
}

function byOrderThenTitle(a: Doc, b: Doc): number {
	const order = (a.data.order ?? Infinity) - (b.data.order ?? Infinity);
	return order || a.data.title.localeCompare(b.data.title);
}

/**
 * The sidebar: the pages at the top first, then one group per folder in
 * alphabetical order. Pages sort by `order`, then by title. Deeper folders
 * belong to their top folder's group.
 */
export async function getNav(): Promise<Nav> {
	const byFolder = new Map<string | null, Doc[]>();
	for (const doc of await getCollection('docs')) {
		const folder = docFolder(doc);
		byFolder.set(folder, [...(byFolder.get(folder) ?? []), doc]);
	}
	// index.md, the home page, is always at the top.
	const top = byFolder
		.get(null)!
		.sort(byOrderThenTitle)
		.map((doc) => {
			if (!doc.data.icon) {
				throw new Error(
					`src/content/docs/${doc.id}.md is at the top of the sidebar: give it an icon`
				);
			}
			return { doc, icon: doc.data.icon };
		});
	const groups = [...byFolder.keys()]
		.filter((folder) => folder !== null)
		.sort()
		.map((folder) => ({
			folder,
			...folderGroup(folder),
			docs: byFolder.get(folder)!.sort(byOrderThenTitle)
		}));
	return { top, groups };
}

/** Every page, in the sidebar's order. */
export function navDocs(nav: Nav): Doc[] {
	return [...nav.top.map((item) => item.doc), ...nav.groups.flatMap((group) => group.docs)];
}

/** The pages before and after this one, in the sidebar's order. */
export function neighbours(nav: Nav, doc: Doc): { prev?: Doc; next?: Doc } {
	const all = navDocs(nav);
	const i = all.findIndex((d) => d.id === doc.id);
	return { prev: all[i - 1], next: all[i + 1] };
}
