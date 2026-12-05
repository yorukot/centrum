import { createSubscriber } from 'svelte/reactivity';
import { API_BASE } from './client';
import type { components } from './schema';

/** Event names, as in openapi.yaml (docs/src/content/docs/api/events.md, "Events"). */
export type RealtimeEventType = components['schemas']['RealtimeEventType'];
/** The JSON payload of one SSE `data:` line, discriminated by `type`. */
export type RealtimeEvent = components['schemas']['RealtimeEvent'];
export type RealtimeEventOf<T extends RealtimeEventType> = Extract<RealtimeEvent, { type: T }>;

export const REALTIME_EVENT_TYPES: readonly RealtimeEventType[] = [
	'message.created',
	'participation.updated',
	'challenge.updated',
	'challenge.created',
	'sync.completed',
	'attachment.created',
	'challenge.merged',
	'challenge.unmerged',
	'prompt.updated',
	'agent.assigned',
	'flag.created',
	'flag.updated',
	'agent.updated',
	'supervisor.message.created'
];

export type ConnectionState = 'idle' | 'connecting' | 'open' | 'reconnecting' | 'closed';

const MIN_DELAY = 1_000;
const MAX_DELAY = 30_000;

type Handler = (event: RealtimeEvent) => void;

/**
 * Server-Sent Events client for `GET /api/v1/events` (web sessions; the workspace's events).
 *
 * - One connection per tab, for the current team (`realtime.connect(teamId)` in the app layout).
 * - Reconnects with exponential backoff + jitter (1 s → 30 s), immediately when the browser
 *   comes back online or the tab becomes visible again.
 * - The server has no replay: subscribe with `onReconnect` to refetch what you display.
 * - `state` is reactive (read it in templates/effects).
 *
 *   $effect(() => realtime.on('message.created', (e) => {
 *     if (e.challenge_id === challengeId) messages.push(e.data.message);
 *   }));
 */
class RealtimeClient {
	#state: ConnectionState = 'idle';
	#lastEventAt: number | null = null;
	#teamId: string | null = null;
	#source: EventSource | null = null;
	#retries = 0;
	#timer: ReturnType<typeof setTimeout> | undefined;
	#connectedOnce = false;
	#handlers = new Map<RealtimeEventType | '*', Set<Handler>>();
	#reconnectHandlers = new Set<() => void>();
	/** Event names beyond the contract's RealtimeEventType (see `listen`). */
	#extraTypes = new Set<string>();
	#notify: (() => void) | null = null;
	#subscribe = createSubscriber((update) => {
		this.#notify = update;
		return () => (this.#notify = null);
	});

	constructor() {
		if (typeof window === 'undefined') return;
		window.addEventListener('online', () => this.#reconnectNow());
		document.addEventListener('visibilitychange', () => {
			if (document.visibilityState === 'visible') this.#reconnectNow();
		});
	}

	/** Connection state (reactive). */
	get state(): ConnectionState {
		this.#subscribe();
		return this.#state;
	}

	/** Timestamp (ms) of the last received event (reactive). */
	get lastEventAt(): number | null {
		this.#subscribe();
		return this.#lastEventAt;
	}

	get teamId(): string | null {
		return this.#teamId;
	}

	/** Open (or switch) the stream for a team. Idempotent for the same team. */
	connect(teamId: string): void {
		if (this.#teamId === teamId && this.#source && this.#state !== 'closed') return;
		this.disconnect();
		this.#teamId = teamId;
		this.#connectedOnce = false;
		this.#retries = 0;
		this.#open();
	}

	disconnect(): void {
		clearTimeout(this.#timer);
		this.#source?.close();
		this.#source = null;
		this.#teamId = null;
		this.#setState('closed');
	}

	/** Subscribe to one event type. Returns an unsubscribe function (return it from `$effect`). */
	on<T extends RealtimeEventType>(
		type: T,
		handler: (event: RealtimeEventOf<T>) => void
	): () => void {
		return this.#add(type, handler as Handler);
	}

	/**
	 * Also receive SSE events whose name is not (yet) in `RealtimeEventType`. They are
	 * delivered to `onAny` handlers.
	 */
	listen(types: readonly string[]): void {
		for (const type of types) {
			if (this.#extraTypes.has(type)) continue;
			this.#extraTypes.add(type);
			this.#source?.addEventListener(type, this.#receive);
		}
	}

	/** Subscribe to every event. */
	onAny(handler: (event: RealtimeEvent) => void): () => void {
		return this.#add('*', handler);
	}

	/** Called after the stream re-opens following a drop (not on the first connect). Refetch here. */
	onReconnect(handler: () => void): () => void {
		this.#reconnectHandlers.add(handler);
		return () => this.#reconnectHandlers.delete(handler);
	}

	#add(key: RealtimeEventType | '*', handler: Handler): () => void {
		const set = this.#handlers.get(key) ?? new Set();
		set.add(handler);
		this.#handlers.set(key, set);
		return () => set.delete(handler);
	}

	#open() {
		const teamId = this.#teamId;
		if (!teamId) return;
		this.#setState(this.#connectedOnce ? 'reconnecting' : 'connecting');

		const source = new EventSource(`${API_BASE}/events`, { withCredentials: true });
		this.#source = source;

		source.onopen = () => {
			const reconnected = this.#connectedOnce;
			this.#connectedOnce = true;
			this.#retries = 0;
			this.#setState('open');
			if (reconnected) this.#reconnectHandlers.forEach((h) => h());
		};

		const receive = this.#receive;
		for (const type of REALTIME_EVENT_TYPES) source.addEventListener(type, receive);
		for (const type of this.#extraTypes) source.addEventListener(type, receive);
		source.onmessage = receive; // events sent without an `event:` field

		source.onerror = () => {
			// Take over from the browser's built-in retry so backoff and state are ours.
			source.close();
			if (this.#source !== source) return;
			this.#source = null;
			this.#scheduleReconnect();
		};
	}

	#receive = (message: MessageEvent<string>) => {
		let event: RealtimeEvent;
		try {
			event = JSON.parse(message.data) as RealtimeEvent;
		} catch {
			return;
		}
		this.#lastEventAt = Date.now();
		this.#notify?.();
		this.#handlers.get(event.type)?.forEach((h) => h(event));
		this.#handlers.get('*')?.forEach((h) => h(event));
	};

	#scheduleReconnect() {
		if (!this.#teamId) return;
		this.#setState('reconnecting');
		const base = Math.min(MAX_DELAY, MIN_DELAY * 2 ** this.#retries);
		const delay = base * (0.75 + Math.random() * 0.5);
		this.#retries++;
		clearTimeout(this.#timer);
		this.#timer = setTimeout(() => this.#open(), delay);
	}

	#reconnectNow() {
		if (!this.#teamId || this.#state !== 'reconnecting') return;
		clearTimeout(this.#timer);
		this.#retries = 0;
		this.#open();
	}

	#setState(state: ConnectionState) {
		if (this.#state === state) return;
		this.#state = state;
		this.#notify?.();
	}
}

export const realtime = new RealtimeClient();
