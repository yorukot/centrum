import { api, notifyError, unwrap, type Schema } from '$lib/api';
import { toast } from '$lib/components/ui/toast';
import { copyText } from '$lib/utils';

export type Prompt = Schema<'Prompt'>;
export type PromptSummary = Schema<'PromptSummary'>;
/** The owner's default prompt an AGENTS.md ends with (`AgentsMd.default_prompt`). */
export type DefaultPromptRef = Schema<'DefaultPromptRef'>;

/** Defaults are personal: each user picks at most one, for the agents they own. */
export const DEFAULT_PROMPT_HINT = "Your default prompt is appended to your agents' AGENTS.md.";

/** Link that opens a prompt in the library. */
export function promptHref(id: string): string {
	return `/prompts?prompt=${encodeURIComponent(id)}`;
}

/** Server limit for `content` (UTF-8 bytes). */
export const PROMPT_MAX_BYTES = 65_536;

const encoder = new TextEncoder();

export function promptBytes(content: string): number {
	return encoder.encode(content).length;
}

/**
 * The server's excerpt is raw Markdown with whitespace collapsed. For the list, drop the
 * noisiest markers (headings, emphasis, inline code, fences, link syntax) and keep the words.
 */
export function plainExcerpt(excerpt: string): string {
	return excerpt
		.replace(/```[\w-]*/g, ' ')
		.replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
		.replace(/(^|\s)#{1,6}\s+/g, '$1')
		.replace(/\*\*|~~|`/g, '')
		.replace(/(^|[\s(])[*_]([^*_\s][^*_]*?)[*_](?=[\s).,:;!?]|$)/g, '$1$2')
		.replace(/\s+/g, ' ')
		.trim();
}

/** Every prompt of the workspace, most recently edited first (follows `next_cursor`). */
export async function listPrompts(): Promise<PromptSummary[]> {
	const items: PromptSummary[] = [];
	let cursor: string | undefined;
	for (let page = 0; page < 25; page++) {
		const list = await unwrap(api.GET('/prompts', { params: { query: { limit: 200, cursor } } }));
		items.push(...list.items);
		if (!list.next_cursor) break;
		cursor = list.next_cursor;
	}
	return items;
}

/** Copy a prompt's Markdown and confirm with a toast. */
export async function copyPromptContent(title: string, content: string): Promise<void> {
	if (await copyText(content)) toast.success(`Copied “${title}”`);
	else toast.error('Could not copy to the clipboard');
}

/** Fetch the full prompt (the list only has an excerpt) and copy its Markdown. */
export async function copyPrompt(id: string, title: string): Promise<void> {
	try {
		const prompt = await unwrap(
			api.GET('/prompts/{promptId}', { params: { path: { promptId: id } } })
		);
		await copyPromptContent(prompt.title, prompt.content);
	} catch (e) {
		notifyError(e, `Could not copy “${title}”`);
	}
}

/**
 * Make the prompt the caller's own default (replacing their previous one) or clear it.
 * Teammates are not affected and no event is broadcast: callers update their state locally.
 * Returns the updated prompt, or null after showing the error.
 */
export async function setDefaultPrompt(
	prompt: { id: string; title: string },
	value: boolean
): Promise<Prompt | null> {
	try {
		const saved = await unwrap(
			api.PATCH('/prompts/{promptId}', {
				params: { path: { promptId: prompt.id } },
				body: { is_default: value }
			})
		);
		if (value) {
			toast.success(`Set “${prompt.title}” as your default`, {
				description: "Your agents' AGENTS.md ends with it."
			});
		} else toast.success(`“${prompt.title}” is no longer your default`);
		return saved;
	} catch (e) {
		notifyError(e, value ? 'Could not set your default prompt' : 'Could not remove your default');
		return null;
	}
}
