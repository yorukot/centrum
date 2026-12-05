import type { ComboboxOption } from '$lib/components/ui/combobox';
import { Persisted } from '$lib/stores/persisted.svelte';
import type { Agent } from './agents';

/**
 * Grouping, filtering and ordering of the Agents list (client-side: the list is not
 * paginated). Display options persist in localStorage like the other list settings.
 */

export type AgentGrouping =
	'challenge' | 'competition' | 'supervisor' | 'harness' | 'status' | 'none';
export type AgentOrdering = 'last-seen' | 'name' | 'created' | 'challenge';
/** The API's freshness, or `archived` for archived agents (shown with "Show archived"). */
export type AgentStatus = 'recent' | 'stale' | 'unknown' | 'archived';
/** Whose agents the list shows: the current user's (default) or everyone's. */
export type AgentOwnerScope = 'mine' | 'everyone';

/** Filter value for "Not assigned" (challenge), "Not set" (harness) and "No supervisor". */
export const NONE = '__none__';

export interface AgentFilters {
	/** Challenge IDs, or NONE for agents without an assignment. */
	challenges: string[];
	competitions: string[];
	/** Harness names, or NONE for agents without one. */
	harnesses: string[];
	statuses: AgentStatus[];
	/** Supervisor IDs, or NONE for agents without a supervisor. */
	supervisors: string[];
}

export const EMPTY_FILTERS: AgentFilters = {
	challenges: [],
	competitions: [],
	harnesses: [],
	statuses: [],
	supervisors: []
};

export const GROUPINGS: AgentGrouping[] = [
	'challenge',
	'competition',
	'supervisor',
	'harness',
	'status',
	'none'
];
export const GROUPING_LABEL: Record<AgentGrouping, string> = {
	challenge: 'Challenge',
	competition: 'Competition',
	supervisor: 'Supervisor',
	harness: 'Harness',
	status: 'Status',
	none: 'No grouping'
};

export const ORDERINGS: AgentOrdering[] = ['last-seen', 'name', 'created', 'challenge'];
export const ORDERING_LABEL: Record<AgentOrdering, string> = {
	'last-seen': 'Last seen',
	name: 'Name',
	created: 'Created',
	challenge: 'Challenge'
};

export const STATUSES: AgentStatus[] = ['recent', 'stale', 'unknown', 'archived'];
// Wording rule: describe what Centrum observed (requests), never "online" or "running".
export const STATUS_LABEL: Record<AgentStatus, string> = {
	recent: 'Seen recently',
	stale: 'Stale',
	unknown: 'Never seen',
	archived: 'Archived'
};

export const NOT_ASSIGNED = 'Not assigned';
export const NO_HARNESS = 'No harness';
export const NO_SUPERVISOR = 'No supervisor';
/** A supervisor that is not listed: archived, with "Show archived" off. */
export const ARCHIVED_SUPERVISOR = 'Archived supervisor';

export function agentStatus(agent: Agent): AgentStatus {
	return agent.archived_at ? 'archived' : agent.freshness;
}

const isOneOf =
	<T extends string>(values: readonly T[]) =>
	(v: unknown): v is T =>
		typeof v === 'string' && (values as readonly string[]).includes(v);

const isStrings = (v: unknown): v is string[] =>
	Array.isArray(v) && v.every((x) => typeof x === 'string');

const isFilters = (v: unknown): v is AgentFilters =>
	typeof v === 'object' && v !== null && Object.values(v).every(isStrings);

/** Persisted display options of the Agents list. */
export class AgentListDisplay {
	#grouping = new Persisted<AgentGrouping>('centrum:agents-group', 'challenge', isOneOf(GROUPINGS));
	// Same key as the former two-value sort, so an existing choice carries over.
	#ordering = new Persisted<AgentOrdering>('centrum:agents-sort', 'last-seen', isOneOf(ORDERINGS));
	#filters = new Persisted<AgentFilters>('centrum:agents-filters', EMPTY_FILTERS, isFilters);
	#collapsed = new Persisted<string[]>('centrum:agents-collapsed', [], isStrings);
	// Own key, so everyone who has not chosen starts with their own agents.
	#owner = new Persisted<AgentOwnerScope>(
		'centrum:agents-owner',
		'mine',
		isOneOf(['mine', 'everyone'] as const)
	);

	get owner(): AgentOwnerScope {
		return this.#owner.current;
	}
	set owner(value: AgentOwnerScope) {
		this.#owner.current = value;
	}

	get grouping(): AgentGrouping {
		return this.#grouping.current;
	}
	set grouping(value: AgentGrouping) {
		this.#grouping.current = value;
	}

	get ordering(): AgentOrdering {
		return this.#ordering.current;
	}
	set ordering(value: AgentOrdering) {
		this.#ordering.current = value;
	}

	get filters(): AgentFilters {
		// Older stored shapes may miss newer keys.
		const f = { ...EMPTY_FILTERS, ...this.#filters.current };
		return { ...f, statuses: f.statuses.filter(isOneOf(STATUSES)) };
	}

	get filterCount(): number {
		return Object.values(this.filters).filter((values) => values.length > 0).length;
	}

	setFilters(patch: Partial<AgentFilters>): void {
		this.#filters.current = { ...this.filters, ...patch };
	}

	/** Add or remove one value of a filter. */
	toggleFilter<K extends keyof AgentFilters>(key: K, value: AgentFilters[K][number]): void {
		const list = this.filters[key] as string[];
		this.setFilters({
			[key]: list.includes(value) ? list.filter((v) => v !== value) : [...list, value]
		});
	}

	clearFilters(): void {
		this.#filters.current = EMPTY_FILTERS;
	}

	isCollapsed(key: string): boolean {
		return this.#collapsed.current.includes(key);
	}

	setCollapsed(key: string, collapsed: boolean): void {
		const rest = this.#collapsed.current.filter((k) => k !== key);
		this.#collapsed.current = collapsed ? [...rest, key] : rest;
	}

	reset(): void {
		this.#grouping.reset();
		this.#ordering.reset();
		this.#filters.reset();
		this.#collapsed.reset();
		this.#owner.reset();
	}
}

export interface AgentGroup {
	key: string;
	label: string;
	/** Challenge groups: the assigned challenge (the header links to it). */
	challengeId?: string;
	/** Challenge groups: the challenge's competition. */
	competitionName?: string;
	status?: AgentStatus;
	/** Supervisor groups: the supervisor (the header links to it). */
	supervisorId?: string;
	/** Supervisor groups: the supervisor is archived, so its workers are unsupervised. */
	archived?: boolean;
	/** The "Not assigned" / "No harness" / "No supervisor" group. */
	none?: boolean;
	agents: Agent[];
}

export interface BuildOptions {
	query: string;
	filters: AgentFilters;
	grouping: AgentGrouping;
	ordering: AgentOrdering;
	/** Extra searchable text per agent ("You" for the current user's agents). */
	searchText?: (agent: Agent) => string;
	/** Competition order: lower first (current competition, then newest). */
	competitionRank: (competitionId: string) => number;
	/** Only agents of this owner (the "Mine" scope); null shows everyone's. */
	ownerId?: string | null;
	/** Listed supervisors by ID: names for the "Supervisor" grouping and search. */
	supervisors?: ReadonlyMap<string, Agent>;
}

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });
const byName = (a: Agent, b: Agent) => collator.compare(a.name, b.name);

function time(value: string | null): number {
	if (!value) return -Infinity;
	const t = Date.parse(value);
	return Number.isNaN(t) ? -Infinity : t;
}

/** Comparator within a group; ties by name (2 < 10). */
function comparator(ordering: AgentOrdering): (a: Agent, b: Agent) => number {
	switch (ordering) {
		case 'last-seen':
			// Most recent first, never seen last.
			return (a, b) => time(b.last_seen_at) - time(a.last_seen_at) || byName(a, b);
		case 'created':
			return (a, b) => time(b.created_at) - time(a.created_at) || byName(a, b);
		case 'challenge':
			// Unassigned last.
			return (a, b) => {
				if (!a.assignment || !b.assignment) {
					return (a.assignment ? 0 : 1) - (b.assignment ? 0 : 1) || byName(a, b);
				}
				return (
					collator.compare(a.assignment.challenge_name, b.assignment.challenge_name) || byName(a, b)
				);
			};
		default:
			return byName;
	}
}

function matches(agent: Agent, f: AgentFilters): boolean {
	const challenge = agent.assignment?.challenge_id ?? NONE;
	if (f.challenges.length && !f.challenges.includes(challenge)) return false;
	if (f.competitions.length && !f.competitions.includes(agent.assignment?.competition_id ?? NONE))
		return false;
	if (f.harnesses.length && !f.harnesses.includes(agent.harness || NONE)) return false;
	if (f.statuses.length && !f.statuses.includes(agentStatus(agent))) return false;
	if (f.supervisors.length && !f.supervisors.includes(agent.supervisor_id ?? NONE)) return false;
	return true;
}

interface Keyed {
	group: Omit<AgentGroup, 'agents'>;
	/** Sort keys of the group: rank first, then label. */
	rank: number;
}

function groupOf(agent: Agent, o: BuildOptions): Keyed {
	const a = agent.assignment;
	switch (o.grouping) {
		case 'challenge':
			return a
				? {
						group: {
							key: `challenge:${a.challenge_id}`,
							label: a.challenge_name,
							challengeId: a.challenge_id,
							competitionName: a.competition_name
						},
						rank: o.competitionRank(a.competition_id)
					}
				: { group: { key: 'challenge:none', label: NOT_ASSIGNED, none: true }, rank: Infinity };
		case 'competition':
			return a
				? {
						group: { key: `competition:${a.competition_id}`, label: a.competition_name },
						rank: o.competitionRank(a.competition_id)
					}
				: { group: { key: 'competition:none', label: NOT_ASSIGNED, none: true }, rank: Infinity };
		case 'supervisor': {
			const id = agent.supervisor_id;
			if (!id)
				return {
					group: { key: 'supervisor:none', label: NO_SUPERVISOR, none: true },
					rank: Infinity
				};
			const supervisor = o.supervisors?.get(id);
			const archived = !supervisor || !!supervisor.archived_at;
			return {
				group: {
					key: `supervisor:${id}`,
					label: supervisor?.name ?? ARCHIVED_SUPERVISOR,
					supervisorId: id,
					archived
				},
				// Archived supervisors' workers after the active ones.
				rank: archived ? 1 : 0
			};
		}
		case 'harness':
			return agent.harness
				? { group: { key: `harness:${agent.harness}`, label: agent.harness }, rank: 0 }
				: { group: { key: 'harness:none', label: NO_HARNESS, none: true }, rank: Infinity };
		case 'status': {
			const status = agentStatus(agent);
			return {
				group: { key: `status:${status}`, label: STATUS_LABEL[status], status },
				rank: STATUSES.indexOf(status)
			};
		}
		default:
			return { group: { key: 'all', label: 'Agents' }, rank: 0 };
	}
}

/** Search, filter, group and order the agents. Empty groups are left out. */
export function buildAgentList(
	agents: readonly Agent[],
	o: BuildOptions
): { groups: AgentGroup[]; shown: number } {
	const q = o.query.trim().toLowerCase();
	const shown = agents.filter((agent) => {
		if (o.ownerId && agent.owner.id !== o.ownerId) return false;
		if (!matches(agent, o.filters)) return false;
		if (!q) return true;
		const a = agent.assignment;
		return [
			agent.name,
			agent.owner.display_name,
			agent.harness ?? '',
			agent.model ?? '',
			a?.challenge_name ?? '',
			a?.competition_name ?? '',
			(agent.supervisor_id && o.supervisors?.get(agent.supervisor_id)?.name) || '',
			o.searchText?.(agent) ?? ''
		]
			.join(' ')
			.toLowerCase()
			.includes(q);
	});

	const groups = new Map<string, Keyed & { agents: Agent[] }>();
	for (const agent of shown) {
		const keyed = groupOf(agent, o);
		const existing = groups.get(keyed.group.key);
		if (existing) existing.agents.push(agent);
		else groups.set(keyed.group.key, { ...keyed, agents: [agent] });
	}

	const compare = comparator(o.ordering);
	const ordered = [...groups.values()].sort(
		(a, b) =>
			a.rank - b.rank ||
			// Challenges of the same competition sit together, by name.
			collator.compare(a.group.competitionName ?? '', b.group.competitionName ?? '') ||
			collator.compare(a.group.label, b.group.label)
	);
	return {
		groups: ordered.map(({ group, agents }) => ({ ...group, agents: agents.sort(compare) })),
		shown: shown.length
	};
}

/**
 * Filter choices from the listed agents (values that occur), plus "Not assigned",
 * "No harness" and "No supervisor". Supervisors are offered only when some agent has one.
 */
export function filterOptions(
	agents: readonly Agent[],
	competitionRank: (competitionId: string) => number,
	supervisorsById: ReadonlyMap<string, Agent> = new Map()
): {
	challenges: ComboboxOption[];
	competitions: ComboboxOption[];
	harnesses: ComboboxOption[];
	supervisors: ComboboxOption[];
} {
	const challenges = new Map<string, ComboboxOption & { rank: number }>();
	const competitions = new Map<string, ComboboxOption & { rank: number }>();
	const harnesses = new Set<string>();
	const supervisors = new Map<string, ComboboxOption & { rank: number }>();
	for (const agent of agents) {
		if (agent.supervisor_id) {
			const supervisor = supervisorsById.get(agent.supervisor_id);
			const archived = !supervisor || !!supervisor.archived_at;
			supervisors.set(agent.supervisor_id, {
				value: agent.supervisor_id,
				label: supervisor?.name ?? ARCHIVED_SUPERVISOR,
				group: archived ? 'Archived' : undefined,
				rank: archived ? 1 : 0
			});
		}
		const a = agent.assignment;
		if (a) {
			const rank = competitionRank(a.competition_id);
			challenges.set(a.challenge_id, {
				value: a.challenge_id,
				label: a.challenge_name,
				group: a.competition_name,
				keywords: [a.competition_name],
				rank
			});
			competitions.set(a.competition_id, {
				value: a.competition_id,
				label: a.competition_name,
				rank
			});
		}
		if (agent.harness) harnesses.add(agent.harness);
	}
	const byRank = (a: ComboboxOption & { rank: number }, b: ComboboxOption & { rank: number }) =>
		a.rank - b.rank ||
		collator.compare(a.group ?? '', b.group ?? '') ||
		collator.compare(a.label, b.label);
	const strip = ({ rank: _rank, ...option }: ComboboxOption & { rank: number }) => option;
	return {
		challenges: [
			...[...challenges.values()].sort(byRank).map(strip),
			{ value: NONE, label: NOT_ASSIGNED }
		],
		competitions: [...competitions.values()].sort(byRank).map(strip),
		harnesses: [
			...[...harnesses].sort(collator.compare).map((h) => ({ value: h, label: h })),
			{ value: NONE, label: NO_HARNESS }
		],
		supervisors: supervisors.size
			? [
					...[...supervisors.values()].sort(byRank).map(strip),
					{ value: NONE, label: NO_SUPERVISOR }
				]
			: []
	};
}
