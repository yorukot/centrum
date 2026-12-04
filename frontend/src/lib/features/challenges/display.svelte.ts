import { Persisted } from '$lib/stores/persisted.svelte';
import type { OfficialSolveStatus } from '$lib/types/domain';
import type { ProgressState } from './progress-state';

export type Grouping = 'progress' | 'category' | 'none';
export type Ordering = 'points' | 'name' | 'progress' | 'human_update' | 'finding' | 'agents';
export type Direction = 'asc' | 'desc';

export interface ListFilters {
	categories: string[];
	/** Automatic progress states (see `progressState`). */
	progress: ProgressState[];
	official: OfficialSolveStatus[];
	/** Only challenges with recently active agents (reported working, recent freshness). */
	activeAgents: boolean;
	/** Only challenges that need attention (any server `attention` reason). */
	attention: boolean;
	/** Only challenges that disappeared from the provider. */
	missing: boolean;
}

export interface ListDisplay {
	grouping: Grouping;
	ordering: Ordering;
	direction: Direction;
	filters: ListFilters;
	/** Collapsed group keys. */
	collapsed: string[];
	/** Hide done challenges (solved internally or officially). */
	hideSolved: boolean;
}

export const EMPTY_FILTERS: ListFilters = {
	categories: [],
	progress: [],
	official: [],
	activeAgents: false,
	attention: false,
	missing: false
};

export const DEFAULT_DISPLAY: ListDisplay = {
	grouping: 'progress',
	ordering: 'points',
	direction: 'desc',
	filters: EMPTY_FILTERS,
	// The Done group starts collapsed.
	collapsed: ['done'],
	hideSolved: false
};

export const GROUPING_LABEL: Record<Grouping, string> = {
	progress: 'Progress',
	category: 'Category',
	none: 'No grouping'
};

export const ORDERING_LABEL: Record<Ordering, string> = {
	points: 'Points',
	name: 'Name',
	progress: 'Last progress',
	human_update: 'Last human update',
	finding: 'Last finding',
	agents: 'Active agents'
};

/** The natural direction of each ordering (what "default" means when picking it). */
export const ORDERING_DEFAULT_DIRECTION: Record<Ordering, Direction> = {
	points: 'desc',
	name: 'asc',
	progress: 'desc',
	human_update: 'desc',
	finding: 'desc',
	agents: 'desc'
};

const isDisplay = (v: unknown): v is ListDisplay =>
	typeof v === 'object' &&
	v !== null &&
	typeof (v as ListDisplay).grouping === 'string' &&
	typeof (v as ListDisplay).ordering === 'string' &&
	typeof (v as ListDisplay).filters === 'object';

/** Count of active filter conditions (for the toolbar). */
export function activeFilterCount(filters: ListFilters): number {
	return (
		(filters.categories.length ? 1 : 0) +
		(filters.progress.length ? 1 : 0) +
		(filters.official.length ? 1 : 0) +
		(filters.activeAgents ? 1 : 0) +
		(filters.attention ? 1 : 0) +
		(filters.missing ? 1 : 0)
	);
}

/**
 * Display options of the challenge list, persisted per competition in localStorage
 * (`centrum:challenge-list:v2:<competitionId>`; v2 since grouping/filtering moved from the
 * manual status to the automatic progress state).
 */
export class ListDisplayStore {
	#store: Persisted<ListDisplay>;

	constructor(competitionId: string) {
		this.#store = new Persisted<ListDisplay>(
			`centrum:challenge-list:v2:${competitionId}`,
			DEFAULT_DISPLAY,
			isDisplay
		);
	}

	get value(): ListDisplay {
		// Older stored shapes may miss newer keys.
		const v = this.#store.current;
		return { ...DEFAULT_DISPLAY, ...v, filters: { ...EMPTY_FILTERS, ...v.filters } };
	}

	update(patch: Partial<ListDisplay>): void {
		this.#store.current = { ...this.value, ...patch };
	}

	setFilters(patch: Partial<ListFilters>): void {
		this.update({ filters: { ...this.value.filters, ...patch } });
	}

	clearFilters(): void {
		this.update({ filters: EMPTY_FILTERS });
	}

	isCollapsed(key: string): boolean {
		return this.value.collapsed.includes(key);
	}

	setCollapsed(key: string, collapsed: boolean): void {
		const rest = this.value.collapsed.filter((k) => k !== key);
		this.update({ collapsed: collapsed ? [...rest, key] : rest });
	}

	reset(): void {
		this.#store.reset();
	}
}
