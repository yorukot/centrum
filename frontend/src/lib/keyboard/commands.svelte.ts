import { untrack } from 'svelte';
import type { IconComponent } from '$lib/components/ui/types';
import { goto } from '$app/navigation';
import { shortcuts } from './shortcuts.svelte';

/**
 * A command palette entry. Pages and features register commands while they are
 * mounted (see `useCommands`); the palette shows every registered command whose
 * `when()` passes, grouped and fuzzy-filtered by label + keywords.
 */
export interface Command {
	/** Unique id. Re-registering an id replaces the previous command. */
	id: string;
	label: string;
	/** Palette section, e.g. "Challenge", "Navigation". Default "Commands". */
	group?: string;
	/** A Lucide (or any) icon component rendered at 16 px. */
	icon?: IconComponent;
	/** Extra search terms (synonyms, ids). */
	keywords?: string[];
	/**
	 * Keyboard binding (see keyboard/keys.ts). Shown in the palette and, unless
	 * `bindShortcut` is false, bound globally while the command is registered.
	 */
	shortcut?: string;
	bindShortcut?: boolean;
	/** Action. Runs after the palette closes. */
	run?: () => unknown;
	/** Navigate here when selected (used when `run` is absent). */
	href?: string;
	/** Open a nested palette page listing these commands instead of running. */
	children?: () => Command[];
	/** Input placeholder for the nested page. */
	placeholder?: string;
	/** Only show (and bind the shortcut) when this returns true. */
	when?: () => boolean;
	/** Higher sorts first; a group is ordered by its highest priority. Default 0. */
	priority?: number;
	/** Muted text after the label (e.g. current value). */
	hint?: string;
}

interface Entry {
	command: Command;
	order: number;
	unbind?: () => void;
}

let order = 0;

class CommandRegistry {
	/**
	 * The registry itself, a plain array. Unregistering runs in effect teardowns, and a
	 * teardown that reads `$state` sees the value from before the current update: it would
	 * drop commands registered in the same update (e.g. a page's, while the app's re-register).
	 */
	#list: Entry[] = [];
	/** Reactive copy of `#list` for the palette. */
	#entries = $state.raw<Entry[]>([]);

	#set(list: Entry[]): void {
		this.#list = list;
		this.#entries = list;
	}

	/** Register commands; returns an unregister function. */
	register(commands: Command[]): () => void {
		const ids = new Set(commands.map((c) => c.id));
		const removed = this.#list.filter((e) => ids.has(e.command.id));
		removed.forEach((e) => e.unbind?.());

		const added: Entry[] = commands.map((command) => ({
			command,
			order: ++order,
			unbind:
				command.shortcut && command.bindShortcut !== false
					? shortcuts.register({
							id: `command:${command.id}`,
							keys: command.shortcut,
							description: command.label,
							group: command.group ?? 'Commands',
							when: command.when,
							handler: () => {
								void runCommand(command);
							}
						})
					: undefined
		}));
		this.#set([...this.#list.filter((e) => !ids.has(e.command.id)), ...added]);

		return () => {
			added.forEach((e) => e.unbind?.());
			this.#set(this.#list.filter((e) => !added.includes(e)));
		};
	}

	/** Visible commands (passing `when`), in registration order. */
	get all(): Command[] {
		return this.#entries.map((e) => e.command).filter((c) => !c.when || c.when());
	}
}

export const commands = new CommandRegistry();

export interface CommandGroup {
	name: string;
	commands: Command[];
}

/** Group and order commands for display. */
export function groupCommands(list: Command[]): CommandGroup[] {
	// A transient local inside a pure function; it never needs to be reactive.
	// eslint-disable-next-line svelte/prefer-svelte-reactivity
	const groups = new Map<string, { commands: Command[]; priority: number; first: number }>();
	list.forEach((command, index) => {
		const name = command.group ?? 'Commands';
		const group = groups.get(name) ?? { commands: [], priority: -Infinity, first: index };
		group.commands.push(command);
		group.priority = Math.max(group.priority, command.priority ?? 0);
		groups.set(name, group);
	});
	return [...groups.entries()]
		.sort(([, a], [, b]) => b.priority - a.priority || a.first - b.first)
		.map(([name, g]) => ({
			name,
			commands: g.commands
				.map((c, i) => ({ c, i }))
				.sort((a, b) => (b.c.priority ?? 0) - (a.c.priority ?? 0) || a.i - b.i)
				.map(({ c }) => c)
		}));
}

export interface PalettePage {
	title: string;
	placeholder?: string;
	commands: () => Command[];
}

/** Open/close state and page stack of the command palette. */
class PaletteState {
	open = $state(false);
	pages = $state.raw<PalettePage[]>([]);

	/** Open the palette, optionally directly on a nested page. */
	show(page?: PalettePage): void {
		this.pages = page ? [page] : [];
		this.open = true;
	}

	hide(): void {
		this.open = false;
	}

	toggle(): void {
		if (this.open) this.hide();
		else this.show();
	}

	push(page: PalettePage): void {
		this.pages = [...this.pages, page];
	}

	pop(): boolean {
		if (this.pages.length === 0) return false;
		this.pages = this.pages.slice(0, -1);
		return true;
	}
}

export const palette = new PaletteState();

/** Execute a command the way the palette does (nested pages open the palette). */
export async function runCommand(command: Command): Promise<void> {
	if (command.children) {
		const page: PalettePage = {
			title: command.label,
			placeholder: command.placeholder,
			commands: command.children
		};
		if (palette.open) palette.push(page);
		else palette.show(page);
		return;
	}
	palette.hide();
	if (command.run) await command.run();
	else if (command.href) await goto(command.href);
}

/**
 * Register commands for the lifetime of the calling component. Pass a function to
 * rebuild the commands when reactive state they close over changes.
 *
 *   useCommands(() => [{ id: 'challenge.join', label: 'Join challenge', group: 'Challenge',
 *     icon: LogIn, shortcut: 'j', run: join }]);
 */
export function useCommands(list: Command[] | (() => Command[])): void {
	$effect(() => {
		const resolved = typeof list === 'function' ? list() : list;
		return untrack(() => commands.register(resolved));
	});
}
