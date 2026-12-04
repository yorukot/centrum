import { defineCollection } from 'astro:content';
import { glob } from 'astro/loaders';
import { z } from 'astro/zod';
import { statSync } from 'node:fs';
import { resolve } from 'node:path';
import { iconNames } from './lib/icon-svg';

// Astro runs in docs/, one folder below the repository's root.
const repoRoot = resolve(process.cwd(), '..');

// A path in the repository that a page explains, from the repository's root:
// a file, or a folder ending in "/". It must exist, so code that moves or goes
// away fails the build until its pages follow.
const codePath = z.string().superRefine((path, ctx) => {
	if (path.startsWith('/') || path.split('/').includes('..')) {
		ctx.addIssue({ code: 'custom', message: `${path}: write it from the repository's root` });
		return;
	}
	const found = statSync(resolve(repoRoot, path), { throwIfNoEntry: false });
	if (!found) {
		ctx.addIssue({
			code: 'custom',
			message: `${path} doesn't exist: update the page for where the code went, and its code list`
		});
	} else if (found.isDirectory() !== path.endsWith('/')) {
		ctx.addIssue({
			code: 'custom',
			message: found.isDirectory()
				? `${path} is a folder: end it with /`
				: `${path} is a file: drop the /`
		});
	}
});

// Every page of the site is a Markdown file in src/content/docs. Its path is
// its URL: agents/inbox.md is /agents/inbox/.
const docs = defineCollection({
	loader: glob({ base: './src/content/docs', pattern: '**/*.md' }),
	schema: z.object({
		title: z.string(),
		/** One sentence under the title, and the page's description for search. */
		description: z.string().optional(),
		/** Where the page sits among its siblings in the sidebar, lowest first. */
		order: z.number().optional(),
		/**
		 * A Lucide icon's name, in kebab-case, for a page at the top of the
		 * sidebar (src/lib/nav.ts).
		 */
		icon: z.enum(iconNames).optional(),
		/**
		 * The code the page explains. An agent about to change a file finds the
		 * pages to read and update by searching for its path.
		 */
		code: z.array(codePath).optional()
	})
});

export const collections = { docs };
