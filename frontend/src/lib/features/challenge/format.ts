import type { Schema } from '$lib/api';

/** Display name of whoever did something: user, agent, or Centrum itself. */
export function actorName(actor: Schema<'Actor'>): string {
	if (actor.kind === 'agent' && actor.agent) return actor.agent.name;
	if (actor.kind === 'human' && actor.user) return actor.user.display_name;
	return 'Centrum';
}

/** 1536 → "1.5 KB". */
export function formatBytes(bytes: number | null | undefined): string {
	if (bytes === null || bytes === undefined) return '';
	if (bytes < 1024) return `${bytes} B`;
	const units = ['KB', 'MB', 'GB', 'TB'];
	let value = bytes / 1024;
	let unit = 0;
	while (value >= 1024 && unit < units.length - 1) {
		value /= 1024;
		unit++;
	}
	return `${value < 10 ? value.toFixed(1) : Math.round(value)} ${units[unit]}`;
}

/** Plain-text one-liner of Markdown (inbox rows, quotes). */
export function plainExcerpt(markdown: string, max = 160): string {
	const text = markdown
		.replace(/```[\s\S]*?```/g, ' [code] ')
		.replace(/`([^`]*)`/g, '$1')
		.replace(/!\[[^\]]*\]\([^)]*\)/g, '')
		.replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
		.replace(/[*_~>#]+/g, '')
		.replace(/\s+/g, ' ')
		.trim();
	return text.length > max ? `${text.slice(0, max - 1)}…` : text;
}
