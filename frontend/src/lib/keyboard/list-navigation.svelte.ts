import { tick, untrack } from 'svelte';
import { SvelteSet } from 'svelte/reactivity';
import { shortcuts } from './shortcuts.svelte';

export interface ListNavigationOptions<T> {
	/** Items in display order (reactive getter). Collapsed groups should be excluded. */
	items: () => readonly T[];
	getId: (item: T) => string;
	/** Enter / double-click. Typically `goto(...)`. */
	onOpen?: (item: T) => void;
	/** Allow `x` multi-selection. Default true. */
	selectable?: boolean;
	/** Wrap from last to first. Default false. */
	loop?: boolean;
	/** Keyboard scope (see shortcuts). Default 'app'. */
	scope?: string;
	/** Disable the shortcuts temporarily (e.g. while an inline editor is open). */
	enabled?: () => boolean;
	/** Help dialog section. Default "List". */
	group?: string;
}

let lists = 0;

/**
 * Keyboard navigation + selection model for dense lists (challenge list, agents, ...).
 *
 * j / k / ↓ / ↑   move focus        Enter   open focused item
 * x               toggle selection  Esc     clear selection, then focus
 * Home / End      first / last      shift+x select range from last toggled
 *
 * Rows receive DOM focus (roving tabindex) so screen readers follow along.
 * Spread `nav.rowProps(item)` onto `<ListRow>`.
 */
export class ListNavigation<T> {
	readonly id = `list-${++lists}`;
	focusedId = $state<string | null>(null);
	readonly selected = new SvelteSet<string>();
	#anchor: string | null = null;
	#options: ListNavigationOptions<T>;

	constructor(options: ListNavigationOptions<T>) {
		this.#options = options;
	}

	get items(): readonly T[] {
		return this.#options.items();
	}

	get focusedIndex(): number {
		const id = this.focusedId;
		if (id === null) return -1;
		return this.items.findIndex((item) => this.#options.getId(item) === id);
	}

	get focusedItem(): T | undefined {
		const index = this.focusedIndex;
		return index >= 0 ? this.items[index] : undefined;
	}

	/** Selected items in display order. */
	get selectedItems(): T[] {
		return this.items.filter((item) => this.selected.has(this.#options.getId(item)));
	}

	isFocused(id: string): boolean {
		return this.focusedId === id;
	}

	isSelected(id: string): boolean {
		return this.selected.has(id);
	}

	/** Focus an item by id; moves DOM focus and scrolls it into view. */
	focus(id: string | null, { dom = true }: { dom?: boolean } = {}): void {
		this.focusedId = id;
		if (id === null || !dom) return;
		void tick().then(() => {
			const el = document.querySelector<HTMLElement>(
				`[data-list="${this.id}"][data-list-item="${CSS.escape(id)}"]`
			);
			if (!el) return;
			el.focus({ preventScroll: true });
			el.scrollIntoView({ block: 'nearest' });
		});
	}

	move(delta: number): void {
		const items = this.items;
		if (items.length === 0) return;
		const current = this.focusedIndex;
		let next: number;
		if (current === -1) next = delta > 0 ? 0 : items.length - 1;
		else if (this.#options.loop) next = (current + delta + items.length) % items.length;
		else next = Math.min(items.length - 1, Math.max(0, current + delta));
		const item = items[next];
		if (item !== undefined) this.focus(this.#options.getId(item));
	}

	next = () => this.move(1);
	previous = () => this.move(-1);

	first = () => {
		const item = this.items[0];
		if (item !== undefined) this.focus(this.#options.getId(item));
	};

	last = () => {
		const item = this.items[this.items.length - 1];
		if (item !== undefined) this.focus(this.#options.getId(item));
	};

	open = (item: T | undefined = this.focusedItem): boolean => {
		if (item === undefined || !this.#options.onOpen) return false;
		this.#options.onOpen(item);
		return true;
	};

	toggleSelected = (id: string | null = this.focusedId): void => {
		if (id === null || this.#options.selectable === false) return;
		if (this.selected.has(id)) this.selected.delete(id);
		else this.selected.add(id);
		this.#anchor = id;
	};

	/** Select every item between the last toggled item and `id` (inclusive). */
	selectRange = (id: string | null = this.focusedId): void => {
		if (id === null || this.#options.selectable === false) return;
		const ids = this.items.map(this.#options.getId);
		const from = this.#anchor ? ids.indexOf(this.#anchor) : -1;
		const to = ids.indexOf(id);
		if (from === -1 || to === -1) return this.toggleSelected(id);
		const [a, b] = from < to ? [from, to] : [to, from];
		ids.slice(a, b + 1).forEach((x) => this.selected.add(x));
	};

	selectAll = (): void => {
		this.items.forEach((item) => this.selected.add(this.#options.getId(item)));
	};

	/** Esc: clear selection first, then focus. Returns false when there was nothing to clear. */
	clear = (): boolean => {
		if (this.selected.size > 0) {
			this.selected.clear();
			return true;
		}
		if (this.focusedId !== null) {
			this.focusedId = null;
			(document.activeElement as HTMLElement | null)?.blur?.();
			return true;
		}
		return false;
	};

	/** Props for each row: spread onto `<ListRow {...nav.rowProps(item)}>`. */
	rowProps(item: T) {
		const id = this.#options.getId(item);
		const focused = this.focusedId === id;
		return {
			'data-list': this.id,
			'data-list-item': id,
			focused,
			selected: this.selected.has(id),
			// Roving tabindex: Tab enters the list on the focused (or first) row.
			tabindex: focused || (this.focusedId === null && this.items[0] === item) ? 0 : -1,
			onpointermove: () => {
				if (this.focusedId !== id) this.focus(id, { dom: false });
			},
			onfocus: () => {
				if (this.focusedId !== id) this.focusedId = id;
			}
		};
	}

	/** Bind j/k/Enter/x/Esc/Home/End. Returns cleanup; `useListNavigation` calls this. */
	bindShortcuts(): () => void {
		const o = this.#options;
		const scope = o.scope ?? 'app';
		const group = o.group ?? 'List';
		const enabled = () => (o.enabled ? o.enabled() : true) && this.items.length > 0;
		const base = { scope, group, when: enabled };
		const offs = [
			shortcuts.register({
				...base,
				id: `${this.id}:next`,
				keys: ['j', 'arrowdown'],
				description: 'Next item',
				handler: () => this.next()
			}),
			shortcuts.register({
				...base,
				id: `${this.id}:prev`,
				keys: ['k', 'arrowup'],
				description: 'Previous item',
				handler: () => this.previous()
			}),
			shortcuts.register({
				...base,
				id: `${this.id}:first`,
				keys: 'home',
				description: 'First item',
				handler: () => this.first(),
				hidden: true
			}),
			shortcuts.register({
				...base,
				id: `${this.id}:last`,
				keys: 'end',
				description: 'Last item',
				handler: () => this.last(),
				hidden: true
			}),
			shortcuts.register({
				...base,
				id: `${this.id}:open`,
				keys: 'enter',
				description: 'Open item',
				handler: () => this.open()
			}),
			shortcuts.register({
				...base,
				id: `${this.id}:clear`,
				keys: 'escape',
				description: 'Clear selection',
				handler: () => this.clear()
			})
		];
		if (o.selectable !== false) {
			offs.push(
				shortcuts.register({
					...base,
					id: `${this.id}:select`,
					keys: 'x',
					description: 'Select item',
					handler: () => (this.focusedId === null ? false : this.toggleSelected())
				}),
				shortcuts.register({
					...base,
					id: `${this.id}:select-range`,
					keys: 'shift+x',
					description: 'Select range',
					handler: () => (this.focusedId === null ? false : this.selectRange())
				})
			);
		}
		return () => offs.forEach((off) => off());
	}
}

/** Create a ListNavigation bound to the calling component's lifetime. */
export function useListNavigation<T>(options: ListNavigationOptions<T>): ListNavigation<T> {
	const nav = new ListNavigation(options);
	$effect(() => untrack(() => nav.bindShortcuts()));
	return nav;
}
