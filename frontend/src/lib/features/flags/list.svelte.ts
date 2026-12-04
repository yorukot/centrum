import { ApiError, api, toProblem, unwrap } from '$lib/api';
import { compareFlags, upsertFlag, type Flag, type FlagCounts, type FlagStatus } from './flags';

const PAGE = 50;

export interface FlagQuery {
	/** `status` filter; null lists every status. */
	statuses: FlagStatus[] | null;
	/** Only this competition; null for all. */
	competitionId: string | null;
}

/**
 * One cursor-paginated view of `GET /flags` (newest first) plus its `counts`. Realtime
 * changes are patched in place: a flag that no longer matches the filter stays until the next
 * reload (so a verdict is visible where you clicked), and a new matching flag is inserted
 * when it falls inside the loaded range.
 */
export class FlagListModel {
	items = $state.raw<Flag[]>([]);
	/** Per status for the competition filter, ignoring the status filter. */
	counts = $state.raw<FlagCounts | null>(null);
	cursor = $state<string | null>(null);
	loading = $state(false);
	loadingMore = $state(false);
	/** The first page arrived at least once for the current query. */
	loaded = $state(false);
	error = $state<ApiError | null>(null);
	#query: FlagQuery;
	#seq = 0;

	constructor(query: FlagQuery) {
		this.#query = query;
	}

	get query(): FlagQuery {
		return this.#query;
	}

	#params(extra: { cursor?: string; limit?: number } = {}) {
		const { statuses, competitionId } = this.#query;
		return {
			query: {
				...(statuses ? { status: statuses } : {}),
				...(competitionId ? { competition_id: competitionId } : {}),
				limit: PAGE,
				...extra
			}
		};
	}

	/** Change the filters and load the first page. */
	setQuery(query: FlagQuery): Promise<void> {
		this.#query = query;
		this.items = [];
		this.cursor = null;
		this.loaded = false;
		this.error = null;
		return this.load();
	}

	/** (Re)load the first page. `silent` keeps the rows on screen (refresh after reconnect). */
	async load({ silent = false }: { silent?: boolean } = {}): Promise<void> {
		const seq = ++this.#seq;
		if (!silent) this.loading = true;
		try {
			const page = await unwrap(api.GET('/flags', { params: this.#params() }));
			if (seq !== this.#seq) return;
			this.items = page.items;
			this.counts = page.counts;
			this.cursor = page.next_cursor;
			this.error = null;
			this.loaded = true;
		} catch (e) {
			if (seq !== this.#seq) return;
			if (!silent || !this.loaded)
				this.error = e instanceof ApiError ? e : new ApiError(toProblem(e));
		} finally {
			if (seq === this.#seq) this.loading = false;
		}
	}

	/** Append the next page. */
	async loadMore(): Promise<void> {
		const cursor = this.cursor;
		if (!cursor || this.loadingMore) return;
		const seq = this.#seq;
		this.loadingMore = true;
		try {
			const page = await unwrap(api.GET('/flags', { params: this.#params({ cursor }) }));
			if (seq !== this.#seq) return;
			// eslint-disable-next-line svelte/prefer-svelte-reactivity -- local scratch set
			const known = new Set(this.items.map((f) => f.id));
			this.items = [...this.items, ...page.items.filter((f) => !known.has(f.id))];
			this.counts = page.counts;
			this.cursor = page.next_cursor;
		} catch (e) {
			if (seq === this.#seq) this.error = e instanceof ApiError ? e : new ApiError(toProblem(e));
		} finally {
			this.loadingMore = false;
		}
	}

	/** Refetch only the counts (tabs, after realtime events). */
	async refreshCounts(): Promise<void> {
		const seq = this.#seq;
		try {
			const page = await unwrap(api.GET('/flags', { params: this.#params({ limit: 1 }) }));
			if (seq === this.#seq) this.counts = page.counts;
		} catch {
			// Keep the last counts; the list itself reports load errors.
		}
	}

	matches(flag: Flag): boolean {
		const { statuses, competitionId } = this.#query;
		return (
			(!statuses || statuses.includes(flag.status)) &&
			(!competitionId || flag.competition.id === competitionId)
		);
	}

	/** Replace a listed flag (our own actions). Never inserts. */
	patch(flag: Flag): void {
		this.items = upsertFlag(this.items, flag, false);
	}

	/**
	 * A realtime change: replace in place, or insert a matching flag that sorts inside the
	 * loaded range. Returns true when it was inserted.
	 */
	apply(flag: Flag): boolean {
		const listed = this.items.some((f) => f.id === flag.id);
		const last = this.items.at(-1);
		this.items = upsertFlag(
			this.items,
			flag,
			(f) => this.loaded && this.matches(f) && (!this.cursor || !last || compareFlags(f, last) <= 0)
		);
		return !listed && this.items.some((f) => f.id === flag.id);
	}
}
