export type ToastTone = 'neutral' | 'success' | 'error' | 'warning' | 'info' | 'loading';

export interface ToastAction {
	label: string;
	onClick: () => void;
}

export interface ToastOptions {
	/** Reuse an id to replace/update an existing toast instead of stacking a new one. */
	id?: string;
	description?: string;
	tone?: ToastTone;
	/** Milliseconds; `Infinity` keeps it until dismissed. Default 5 s (errors 8 s, loading ∞). */
	duration?: number;
	action?: ToastAction;
}

export interface ToastItem {
	id: string;
	title: string;
	description?: string;
	tone: ToastTone;
	duration: number;
	action?: ToastAction;
}

const MAX_VISIBLE = 4;
let counter = 0;

class ToastStore {
	items = $state<ToastItem[]>([]);
	#timers = new Map<
		string,
		{ handle?: ReturnType<typeof setTimeout>; remaining: number; started: number }
	>();
	#paused = false;

	show(title: string, options: ToastOptions = {}): string {
		const tone = options.tone ?? 'neutral';
		const duration =
			options.duration ?? (tone === 'loading' ? Infinity : tone === 'error' ? 8000 : 5000);
		const id = options.id ?? `toast-${++counter}`;
		const item: ToastItem = {
			id,
			title,
			description: options.description,
			tone,
			duration,
			action: options.action
		};

		const index = this.items.findIndex((t) => t.id === id);
		if (index >= 0) this.items[index] = item;
		else this.items = [...this.items, item].slice(-MAX_VISIBLE);

		this.#schedule(id, duration);
		return id;
	}

	dismiss(id?: string): void {
		const ids = id ? [id] : this.items.map((t) => t.id);
		for (const x of ids) {
			const timer = this.#timers.get(x);
			if (timer?.handle) clearTimeout(timer.handle);
			this.#timers.delete(x);
		}
		this.items = this.items.filter((t) => !ids.includes(t.id));
	}

	/** Pause all timers (pointer over the toaster). */
	pause(): void {
		if (this.#paused) return;
		this.#paused = true;
		const now = Date.now();
		for (const timer of this.#timers.values()) {
			if (timer.handle) clearTimeout(timer.handle);
			timer.handle = undefined;
			timer.remaining -= now - timer.started;
		}
	}

	resume(): void {
		if (!this.#paused) return;
		this.#paused = false;
		for (const [id, timer] of this.#timers) this.#schedule(id, timer.remaining);
	}

	#schedule(id: string, duration: number) {
		const existing = this.#timers.get(id);
		if (existing?.handle) clearTimeout(existing.handle);
		if (!Number.isFinite(duration)) {
			this.#timers.delete(id);
			return;
		}
		const timer = {
			remaining: Math.max(1000, duration),
			started: Date.now(),
			handle: undefined
		} as {
			handle?: ReturnType<typeof setTimeout>;
			remaining: number;
			started: number;
		};
		if (!this.#paused) timer.handle = setTimeout(() => this.dismiss(id), timer.remaining);
		this.#timers.set(id, timer);
	}
}

export const toastStore = new ToastStore();

type ToastFn = (title: string, options?: ToastOptions) => string;

/**
 * Show a toast. Render `<Toaster />` once (root layout).
 *
 *   toast('Copied link');
 *   toast.success('Competition synced', { description: '42 challenges' });
 *   const id = toast.loading('Syncing…'); … toast.success('Synced', { id });
 *   await toast.promise(api.sync(), { loading: 'Syncing…', success: 'Synced', error: 'Sync failed' });
 */
export const toast = Object.assign(
	((title, options) => toastStore.show(title, options)) as ToastFn,
	{
		success: ((title, options) =>
			toastStore.show(title, { ...options, tone: 'success' })) as ToastFn,
		error: ((title, options) => toastStore.show(title, { ...options, tone: 'error' })) as ToastFn,
		warning: ((title, options) =>
			toastStore.show(title, { ...options, tone: 'warning' })) as ToastFn,
		info: ((title, options) => toastStore.show(title, { ...options, tone: 'info' })) as ToastFn,
		loading: ((title, options) =>
			toastStore.show(title, { ...options, tone: 'loading' })) as ToastFn,
		dismiss: (id?: string) => toastStore.dismiss(id),
		async promise<T>(
			promise: Promise<T>,
			messages: {
				loading: string;
				success: string | ((value: T) => string);
				error: string | ((error: unknown) => string);
			}
		): Promise<T> {
			const id = toastStore.show(messages.loading, { tone: 'loading' });
			try {
				const value = await promise;
				const title =
					typeof messages.success === 'function' ? messages.success(value) : messages.success;
				toastStore.show(title, { id, tone: 'success' });
				return value;
			} catch (error) {
				const title = typeof messages.error === 'function' ? messages.error(error) : messages.error;
				toastStore.show(title, { id, tone: 'error' });
				throw error;
			}
		}
	}
);
