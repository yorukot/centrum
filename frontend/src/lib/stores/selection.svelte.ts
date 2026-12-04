import { Persisted } from './persisted.svelte';

const isStringOrNull = (v: unknown): v is string | null => v === null || typeof v === 'string';

/**
 * The web UI's current selection: which competition the sidebar expands. Persisted in
 * localStorage. There is one workspace per installation, so nothing else is chosen.
 *
 * This holds IDs only. Fetch the competition objects through the API.
 */
class SelectionStore {
	#competitionId = new Persisted<string | null>('centrum:competition', null, isStringOrNull);

	/** The current competition (null if none chosen yet). */
	get competitionId(): string | null {
		return this.#competitionId.current;
	}

	set competitionId(id: string | null) {
		this.#competitionId.current = id;
	}

	clear(): void {
		this.#competitionId.reset();
	}
}

export const selection = new SelectionStore();
