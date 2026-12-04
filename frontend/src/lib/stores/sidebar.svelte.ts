import { MediaQuery } from 'svelte/reactivity';
import { Persisted } from './persisted.svelte';

const isBool = (v: unknown): v is boolean => typeof v === 'boolean';
const isBoolRecord = (v: unknown): v is Record<string, boolean> =>
	typeof v === 'object' && v !== null && Object.values(v).every(isBool);

/**
 * Sidebar layout state. On wide screens the sidebar is docked and its collapsed
 * state is persisted; below 768 px it becomes an overlay that closes on navigation.
 */
class SidebarStore {
	#collapsed = new Persisted<boolean>('centrum:sidebar-collapsed', false, isBool);
	#sections = new Persisted<Record<string, boolean>>('centrum:sidebar-sections', {}, isBoolRecord);
	#narrow = new MediaQuery('max-width: 767px', false);
	/** Overlay open state on narrow screens (not persisted). */
	mobileOpen = $state(false);

	/** True below 768 px: the sidebar is an overlay. */
	get narrow(): boolean {
		return this.#narrow.current;
	}

	get collapsed(): boolean {
		return this.#collapsed.current;
	}

	set collapsed(value: boolean) {
		this.#collapsed.current = value;
	}

	/** Whether the sidebar is currently shown (docked or as overlay). */
	get visible(): boolean {
		return this.narrow ? this.mobileOpen : !this.collapsed;
	}

	toggle(): void {
		if (this.narrow) this.mobileOpen = !this.mobileOpen;
		else this.#collapsed.current = !this.#collapsed.current;
	}

	/** Expanded state of a collapsible sidebar section or item. */
	isExpanded(id: string, fallback = true): boolean {
		return this.#sections.current[id] ?? fallback;
	}

	setExpanded(id: string, expanded: boolean): void {
		this.#sections.current = { ...this.#sections.current, [id]: expanded };
	}
}

export const sidebar = new SidebarStore();
