import { ApiError, api, toProblem, unwrap, type Schema } from '$lib/api';

type Message = Schema<'Message'>;
type Activity = Schema<'Activity'>;

const PAGE = 100;
/** `before` for the newest page when the latest seq is unknown. */
const NEWEST = Number.MAX_SAFE_INTEGER;

/**
 * The message history of a challenge's workspace, kept sorted by `seq` and de-duplicated by
 * `id` (sends, realtime events and refetches can overlap). Loads the newest page first and
 * pages backwards; `catchUp()` fetches anything after the newest loaded seq (after a
 * reconnect, or when a realtime event reveals a gap).
 */
export class MessageTimeline {
	messages = $state.raw<Message[]>([]);
	loading = $state(false);
	loadingOlder = $state(false);
	hasOlder = $state(false);
	error = $state<ApiError | null>(null);
	#challengeId: string;
	#forAgent: string | undefined;

	constructor(challengeId: string, options: { forAgentId?: string } = {}) {
		this.#challengeId = challengeId;
		this.#forAgent = options.forAgentId;
	}

	get latestSeq(): number {
		return this.messages.at(-1)?.seq ?? 0;
	}

	#query(extra: { after?: number; before?: number }) {
		return {
			...extra,
			limit: PAGE,
			...(this.#forAgent ? { for_agent_id: this.#forAgent } : {})
		};
	}

	async loadLatest(): Promise<void> {
		this.loading = true;
		try {
			const page = await unwrap(
				api.GET('/challenges/{challengeId}/messages', {
					params: {
						path: { challengeId: this.#challengeId },
						query: this.#query({ before: NEWEST })
					}
				})
			);
			this.messages = page.items;
			this.hasOlder = page.has_more;
			this.error = null;
		} catch (e) {
			this.error = e instanceof ApiError ? e : new ApiError(toProblem(e));
		} finally {
			this.loading = false;
		}
	}

	async loadOlder(): Promise<void> {
		const first = this.messages[0];
		if (!first || this.loadingOlder) return;
		this.loadingOlder = true;
		try {
			const page = await unwrap(
				api.GET('/challenges/{challengeId}/messages', {
					params: {
						path: { challengeId: this.#challengeId },
						query: this.#query({ before: first.seq })
					}
				})
			);
			this.#merge(page.items);
			this.hasOlder = page.has_more;
		} catch (e) {
			this.error = e instanceof ApiError ? e : new ApiError(toProblem(e));
		} finally {
			this.loadingOlder = false;
		}
	}

	/** Fetch every message after the newest one we have. */
	async catchUp(): Promise<void> {
		let after = this.latestSeq;
		for (let i = 0; i < 20; i++) {
			const page = await unwrap(
				api.GET('/challenges/{challengeId}/messages', {
					params: { path: { challengeId: this.#challengeId }, query: this.#query({ after }) }
				})
			).catch(() => null);
			if (!page) return;
			this.#merge(page.items);
			if (!page.has_more || page.items.length === 0) return;
			after = page.next_cursor;
		}
	}

	/** Add a message from a send or a realtime event; fills gaps when seqs were skipped. */
	add(message: Message): void {
		const gap = this.messages.length > 0 && message.seq > this.latestSeq + 1;
		this.#merge([message]);
		if (gap) void this.catchUp();
	}

	/** Replace a message in place (e.g. receipts refreshed). */
	replace(message: Message): void {
		this.messages = this.messages.map((m) => (m.id === message.id ? message : m));
	}

	has(id: string): boolean {
		return this.messages.some((m) => m.id === id);
	}

	#merge(items: Message[]) {
		if (items.length === 0) return;
		// Local scratch map, not reactive state.
		// eslint-disable-next-line svelte/prefer-svelte-reactivity
		const byId = new Map(this.messages.map((m) => [m.id, m]));
		for (const item of items) byId.set(item.id, item);
		this.messages = [...byId.values()].sort((a, b) => a.seq - b.seq);
	}
}

/** Activity events of a challenge, newest first from the API, kept oldest first here. */
export class ActivityFeed {
	items = $state.raw<Activity[]>([]);
	cursor = $state<string | null>(null);
	loading = $state(false);
	error = $state<ApiError | null>(null);
	#challengeId: string;

	constructor(challengeId: string) {
		this.#challengeId = challengeId;
	}

	async load(): Promise<void> {
		this.loading = true;
		try {
			const page = await unwrap(
				api.GET('/challenges/{challengeId}/activities', {
					params: { path: { challengeId: this.#challengeId }, query: { limit: 100 } }
				})
			);
			this.items = [...page.items].reverse();
			this.cursor = page.next_cursor;
			this.error = null;
		} catch (e) {
			this.error = e instanceof ApiError ? e : new ApiError(toProblem(e));
		} finally {
			this.loading = false;
		}
	}

	async loadMore(): Promise<void> {
		if (!this.cursor) return;
		const page = await unwrap(
			api.GET('/challenges/{challengeId}/activities', {
				params: {
					path: { challengeId: this.#challengeId },
					query: { limit: 100, cursor: this.cursor }
				}
			})
		).catch(() => null);
		if (!page) return;
		// eslint-disable-next-line svelte/prefer-svelte-reactivity -- local scratch set
		const known = new Set(this.items.map((a) => a.id));
		this.items = [...page.items.filter((a) => !known.has(a.id)).reverse(), ...this.items];
		this.cursor = page.next_cursor;
	}
}
