/**
 * Reactive state mirrored to localStorage (JSON). Reads synchronously at
 * construction, writes on every assignment, and follows changes made in other tabs.
 *
 *   const density = new Persisted('centrum:density', 'compact');
 *   density.current = 'comfortable';
 */
export class Persisted<T> {
	#key: string;
	#fallback: T;
	#validate?: (value: unknown) => value is T;
	#value = $state() as T;

	constructor(key: string, fallback: T, validate?: (value: unknown) => value is T) {
		this.#key = key;
		this.#fallback = fallback;
		this.#validate = validate;
		this.#value = this.#read();

		if (typeof window !== 'undefined') {
			window.addEventListener('storage', (event) => {
				if (event.key === this.#key) this.#value = this.#read();
			});
		}
	}

	get current(): T {
		return this.#value;
	}

	set current(value: T) {
		this.#value = value;
		if (typeof localStorage === 'undefined') return;
		try {
			localStorage.setItem(this.#key, JSON.stringify(value));
		} catch {
			// Storage full or disabled: keep the in-memory value.
		}
	}

	reset(): void {
		this.#value = this.#fallback;
		try {
			localStorage.removeItem(this.#key);
		} catch {
			// ignore
		}
	}

	#read(): T {
		if (typeof localStorage === 'undefined') return this.#fallback;
		try {
			const raw = localStorage.getItem(this.#key);
			if (raw === null) return this.#fallback;
			const parsed: unknown = JSON.parse(raw);
			if (this.#validate && !this.#validate(parsed)) return this.#fallback;
			return parsed as T;
		} catch {
			return this.#fallback;
		}
	}
}
