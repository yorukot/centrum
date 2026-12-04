import { untrack } from 'svelte';
import { isEditableTarget } from '$lib/utils/dom';
import { parseBinding, chordFromEvent } from './keys';

export interface ShortcutOptions {
	/** Stable id; registering the same id again replaces the earlier binding. */
	id?: string;
	/** One binding or alternatives: 'mod+k', 'g i', ['j', 'arrowdown']. See keys.ts. */
	keys: string | string[];
	/** Shown in the `?` help dialog. */
	description: string;
	/** Help dialog section. Default "General". */
	group?: string;
	/** Return `false` to decline (the event continues to other shortcuts and is not prevented). */
	handler: (event: KeyboardEvent) => void | boolean;
	/** Fire even while typing in an input/textarea/contenteditable. Default false. */
	allowInInput?: boolean;
	/**
	 * Layer the shortcut belongs to. Default `'app'`. Only shortcuts of the top-most
	 * scope fire (dialogs push `'modal'`); `'*'` fires in every scope.
	 */
	scope?: string;
	/** Extra runtime guard, evaluated on keydown. */
	when?: () => boolean;
	/** Hide from the help dialog. */
	hidden?: boolean;
	/** Call preventDefault when handled. Default true. */
	preventDefault?: boolean;
}

export interface RegisteredShortcut extends ShortcutOptions {
	id: string;
	bindings: string[][];
	order: number;
}

const SEQUENCE_TIMEOUT = 1500;
let counter = 0;

class ShortcutRegistry {
	// Plain arrays are the registry; the `$state` copies are for reactive readers. Unregistering
	// runs in effect teardowns, where `$state` reads return the value from before the current
	// update, so updating from the reactive copies could drop entries added in the same update.
	#list: RegisteredShortcut[] = [];
	#items = $state.raw<RegisteredShortcut[]>([]);
	#scopeList: string[] = ['app'];
	#scopes = $state.raw<string[]>(['app']);
	#buffer: string[] = [];
	#timer: ReturnType<typeof setTimeout> | undefined;

	/** Every registered shortcut (reactive), latest registration last. */
	get all(): readonly RegisteredShortcut[] {
		return this.#items;
	}

	/** Shortcuts for the help dialog, grouped and de-duplicated. */
	get visible(): readonly RegisteredShortcut[] {
		return this.#items.filter((s) => !s.hidden);
	}

	get activeScope(): string {
		return this.#scopes[this.#scopes.length - 1] ?? 'app';
	}

	/** Register a shortcut. Returns an unregister function. */
	register(options: ShortcutOptions): () => void {
		const id = options.id ?? `shortcut-${++counter}`;
		const keys = Array.isArray(options.keys) ? options.keys : [options.keys];
		const entry: RegisteredShortcut = {
			...options,
			id,
			bindings: keys.map(parseBinding),
			order: ++counter
		};
		this.#setItems([...this.#list.filter((s) => s.id !== id), entry]);
		return () => {
			this.#setItems(this.#list.filter((s) => s !== entry));
		};
	}

	#setItems(list: RegisteredShortcut[]): void {
		this.#list = list;
		this.#items = list;
	}

	#setScopes(list: string[]): void {
		this.#scopeList = list;
		this.#scopes = list;
	}

	/**
	 * Enter a keyboard layer (e.g. 'modal' while a dialog is open). Shortcuts of lower
	 * layers stop firing until the returned function is called.
	 */
	pushScope(scope: string): () => void {
		const token = `${scope}`;
		this.#setScopes([...this.#scopeList, token]);
		let popped = false;
		return () => {
			if (popped) return;
			popped = true;
			const index = this.#scopeList.lastIndexOf(token);
			if (index > 0) this.#setScopes(this.#scopeList.toSpliced(index, 1));
		};
	}

	/** Attach the global keydown listener. Call once (root layout); returns cleanup. */
	install(): () => void {
		const listener = (event: KeyboardEvent) => this.handle(event);
		window.addEventListener('keydown', listener);
		return () => window.removeEventListener('keydown', listener);
	}

	handle(event: KeyboardEvent): void {
		if (event.defaultPrevented || event.isComposing) return;
		const chord = chordFromEvent(event);
		if (!chord) return;

		// Typing in a field, or navigating an open menu/listbox, owns the plain keys.
		const busy =
			isEditableTarget(event.target) ||
			(event.target instanceof Element &&
				event.target.closest('[role="menu"],[role="menubar"],[role="listbox"]') !== null);
		const scope = this.activeScope;

		const candidates = this.#items
			.filter((s) => s.scope === '*' || (s.scope ?? 'app') === scope)
			.filter((s) => !busy || s.allowInInput);

		if (event.repeat && this.#buffer.length > 0) return;

		if (this.#tryRun([...this.#buffer, chord], candidates, event)) return;
		if (this.#buffer.length > 0 && this.#tryRun([chord], candidates, event)) return;
	}

	#tryRun(sequence: string[], candidates: RegisteredShortcut[], event: KeyboardEvent): boolean {
		const matches = (binding: string[]) =>
			binding.length === sequence.length && binding.every((c, i) => c === sequence[i]);
		const isPrefix = (binding: string[]) =>
			binding.length > sequence.length && sequence.every((c, i) => c === binding[i]);

		// Latest registration wins: page-level shortcuts override global ones.
		const exact = candidates
			.filter((s) => s.bindings.some(matches))
			.sort((a, b) => b.order - a.order);

		for (const shortcut of exact) {
			if (shortcut.when && !shortcut.when()) continue;
			const result = shortcut.handler(event);
			if (result === false) continue;
			if (shortcut.preventDefault !== false) event.preventDefault();
			this.#resetBuffer();
			return true;
		}

		if (candidates.some((s) => s.bindings.some(isPrefix) && (!s.when || s.when()))) {
			this.#buffer = sequence;
			clearTimeout(this.#timer);
			this.#timer = setTimeout(() => this.#resetBuffer(), SEQUENCE_TIMEOUT);
			event.preventDefault();
			return true;
		}

		this.#resetBuffer();
		return false;
	}

	#resetBuffer() {
		this.#buffer = [];
		clearTimeout(this.#timer);
	}
}

export const shortcuts = new ShortcutRegistry();

/**
 * Register a shortcut for the lifetime of the calling component.
 *
 *   useShortcut({ keys: 'c', description: 'Compose message', handler: () => composer.focus() });
 */
export function useShortcut(options: ShortcutOptions | (() => ShortcutOptions)): void {
	$effect(() => {
		const resolved = typeof options === 'function' ? options() : options;
		return untrack(() => shortcuts.register(resolved));
	});
}

/** Push a keyboard scope while `active()` is true (used by dialogs). */
export function useShortcutScope(scope: string, active: () => boolean): void {
	$effect(() => {
		if (!active()) return;
		return untrack(() => shortcuts.pushScope(scope));
	});
}
