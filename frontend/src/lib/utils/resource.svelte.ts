import { untrack } from 'svelte';
import { ApiError, toProblem } from '$lib/api';

/**
 * Minimal async resource for pages: `data`, `error`, `loading`, `reload()`.
 * Stale responses (an older request finishing after a newer one) are dropped.
 *
 *   const agents = new Resource(() => unwrap(api.GET('/agents', …)));
 *   $effect(() => { void teamId; agents.reload(); });
 *   {#if agents.loading && !agents.data}<SkeletonList />{:else if agents.error}<LoadError …/>{/if}
 */
export class Resource<T> {
	data = $state<T | undefined>(undefined);
	error = $state<ApiError | null>(null);
	loading = $state(false);
	#fetch: () => Promise<T>;
	#seq = 0;

	constructor(fetcher: () => Promise<T>, initial?: T) {
		this.#fetch = fetcher;
		this.data = initial;
	}

	/**
	 * Fetch again. `silent` keeps `loading` false (background refresh after realtime events).
	 * The fetcher runs untracked: an effect that calls `reload()` re-runs only for the values
	 * it reads itself (`void competitionId`), never for state the fetcher happens to read.
	 */
	async reload({ silent = false }: { silent?: boolean } = {}): Promise<T | undefined> {
		const seq = ++this.#seq;
		if (!silent) this.loading = true;
		try {
			const value = await untrack(() => this.#fetch());
			if (seq !== this.#seq) return this.data;
			this.data = value;
			this.error = null;
			return value;
		} catch (e) {
			if (seq === this.#seq) {
				// A failed background refresh keeps showing the last good data.
				if (!silent || this.data === undefined)
					this.error = e instanceof ApiError ? e : new ApiError(toProblem(e));
			}
			return this.data;
		} finally {
			if (seq === this.#seq) this.loading = false;
		}
	}

	/** Replace the data locally (optimistic updates, realtime patches). */
	set(value: T): void {
		this.data = value;
	}

	/** Forget data and error (e.g. when the page's subject changes). */
	clear(): void {
		this.#seq++;
		this.data = undefined;
		this.error = null;
		this.loading = false;
	}
}
