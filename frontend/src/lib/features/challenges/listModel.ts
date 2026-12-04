import type { Schema } from '$lib/api';
import type { ListDisplay, Ordering } from './display.svelte';
import {
	PROGRESS_LABEL,
	PROGRESS_STATES,
	isDone,
	type AttentionReason,
	type ProgressState
} from './progress-state';

type Row = Schema<'ChallengeSummary'>;

/** One rendered row. Merged challenges sit under their primary (`depth: 1`). */
export interface ListEntry {
	challenge: Row;
	depth: 0 | 1;
	/** Set for a merged challenge whose primary is not shown: "merged into …". */
	mergedInto: { id: string; name: string } | null;
	/** Number of merged challenges shown under this primary. */
	childCount: number;
	/** Last nested row under its primary (connector shape). */
	lastChild: boolean;
}

export interface ListGroup {
	key: string;
	label: string;
	/** For progress groups (icon). */
	progress?: ProgressState;
	/** For category groups (badge). */
	category?: string;
	entries: ListEntry[];
}

export interface BuildOptions {
	/** Free-text filter (name, category, tags, external id). */
	query: string;
	/** `?category=` link scope (old links; nothing in the nav points to it any more). */
	scopeCategory: string | null;
}

/**
 * The server's urgency weights (`sort=attention`): flag pending 16, blocked 8, unanswered 4,
 * assigned 2, stalled 1.
 */
const ATTENTION_WEIGHT: Record<AttentionReason, number> = {
	flag_pending: 16,
	blocked: 8,
	unanswered_request: 4,
	assigned_not_started: 2,
	stalled: 1
};

export function attentionWeight(row: Pick<Row, 'attention'>): number {
	return row.attention.reduce((sum, reason) => sum + (ATTENTION_WEIGHT[reason] ?? 0), 0);
}

function time(value: string | null): number | null {
	if (!value) return null;
	const t = Date.parse(value);
	return Number.isNaN(t) ? null : t;
}

/** Comparator for an ordering; nulls always sort last; ties fall back to name. */
export function comparator(ordering: Ordering, direction: 'asc' | 'desc') {
	const sign = direction === 'asc' ? 1 : -1;
	const byName = (a: Row, b: Row) =>
		a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' });
	const nullable = (a: number | null, b: number | null) => {
		if (a === null && b === null) return 0;
		if (a === null) return 1;
		if (b === null) return -1;
		return (a - b) * sign;
	};
	return (a: Row, b: Row): number => {
		let result = 0;
		switch (ordering) {
			case 'points':
				result = (a.points - b.points) * sign;
				break;
			case 'name':
				result = byName(a, b) * sign;
				break;
			case 'human_update':
				result = nullable(time(a.last_human_update_at), time(b.last_human_update_at));
				break;
			case 'finding':
				result = nullable(time(a.last_finding_at), time(b.last_finding_at));
				break;
			case 'progress':
				result = nullable(time(a.last_progress_at), time(b.last_progress_at));
				break;
			case 'agents':
				result =
					(a.active_agent_count - b.active_agent_count) * sign ||
					(a.agent_participant_count - b.agent_participant_count) * sign;
				break;
		}
		return result || byName(a, b);
	};
}

export function matchesQuery(row: Row, query: string): boolean {
	const q = query.trim().toLowerCase();
	if (!q) return true;
	return (
		row.name.toLowerCase().includes(q) ||
		row.category.toLowerCase().includes(q) ||
		row.tags.some((t) => t.toLowerCase().includes(q)) ||
		(row.external_id ?? '').toLowerCase() === q
	);
}

/** Filters, groups, sorts and nests the challenge rows for display. */
export function buildList(rows: readonly Row[], display: ListDisplay, options: BuildOptions) {
	const f = display.filters;
	const byId = new Map(rows.map((r) => [r.id, r]));

	const passes = (row: Row): boolean =>
		(!options.scopeCategory || row.category === options.scopeCategory) &&
		(!display.hideSolved || !isDone(row)) &&
		(f.categories.length === 0 || f.categories.includes(row.category)) &&
		(f.progress.length === 0 || f.progress.includes(row.progress_state)) &&
		(f.official.length === 0 || f.official.includes(row.official_status)) &&
		(!f.activeAgents || row.active_agent_count > 0) &&
		(!f.attention || row.attention.length > 0) &&
		(!f.missing || row.provider_presence === 'missing') &&
		matchesQuery(row, options.query);

	const visible = rows.filter(passes);
	const visibleIds = new Set(visible.map((r) => r.id));

	// Children whose primary is visible are nested; the rest stand alone with a hint.
	const children = new Map<string, Row[]>();
	const topLevel: { row: Row; mergedInto: ListEntry['mergedInto'] }[] = [];
	for (const row of visible) {
		const parentId = row.merged_into_id;
		if (parentId && visibleIds.has(parentId)) {
			const list = children.get(parentId) ?? [];
			list.push(row);
			children.set(parentId, list);
		} else if (parentId) {
			const parent = byId.get(parentId);
			topLevel.push({
				row,
				mergedInto: { id: parentId, name: parent?.name ?? 'another challenge' }
			});
		} else {
			topLevel.push({ row, mergedInto: null });
		}
	}

	// Challenges that need attention come first within each group, most urgent first.
	const byOrdering = comparator(display.ordering, display.direction);
	const compare = (a: Row, b: Row) => attentionWeight(b) - attentionWeight(a) || byOrdering(a, b);
	const groupKey = (row: Row): string => {
		if (display.grouping === 'progress') return row.progress_state;
		if (display.grouping === 'category') return `category:${row.category}`;
		return 'all';
	};

	const buckets = new Map<string, typeof topLevel>();
	for (const item of topLevel) {
		const key = groupKey(item.row);
		const list = buckets.get(key) ?? [];
		list.push(item);
		buckets.set(key, list);
	}

	const toEntries = (items: typeof topLevel): ListEntry[] =>
		items
			.sort((a, b) => compare(a.row, b.row))
			.flatMap(({ row, mergedInto }) => {
				const kids = (children.get(row.id) ?? []).sort(compare);
				return [
					{
						challenge: row,
						depth: 0 as const,
						mergedInto,
						childCount: kids.length,
						lastChild: false
					},
					...kids.map((kid, i) => ({
						challenge: kid,
						depth: 1 as const,
						mergedInto: null,
						childCount: 0,
						lastChild: i === kids.length - 1
					}))
				];
			});

	let groups: ListGroup[];
	if (display.grouping === 'progress') {
		// Empty groups are hidden, like empty category groups.
		groups = PROGRESS_STATES.map((progress) => ({
			key: progress,
			label: PROGRESS_LABEL[progress],
			progress,
			entries: toEntries(buckets.get(progress) ?? [])
		})).filter((g) => g.entries.length > 0);
	} else if (display.grouping === 'category') {
		groups = [...buckets.entries()]
			.map(([key, items]) => {
				const category = key.slice('category:'.length);
				return { key, label: category, category, entries: toEntries(items) };
			})
			.sort((a, b) => a.label.localeCompare(b.label, undefined, { sensitivity: 'base' }));
	} else {
		groups = [
			{ key: 'all', label: 'All challenges', entries: toEntries(buckets.get('all') ?? []) }
		];
	}

	return { groups, shown: visible.length, total: rows.length };
}
