<script lang="ts">
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import Kbd from '$lib/components/ui/Kbd.svelte';
	import { shortcutHelp } from './help.svelte';
	import { shortcuts, type RegisteredShortcut } from './shortcuts.svelte';

	const ORDER = ['General', 'Navigation', 'List'];

	const groups = $derived.by(() => {
		// Transient locals rebuilt on every derive; they never need to be reactive.
		// eslint-disable-next-line svelte/prefer-svelte-reactivity
		const map = new Map<string, RegisteredShortcut[]>();
		// eslint-disable-next-line svelte/prefer-svelte-reactivity
		const seen = new Set<string>();
		for (const shortcut of shortcuts.visible) {
			const group = shortcut.group ?? 'General';
			const key = `${group}:${shortcut.description}`;
			if (seen.has(key)) continue;
			seen.add(key);
			map.set(group, [...(map.get(group) ?? []), shortcut]);
		}
		return [...map.entries()].sort(([a], [b]) => {
			const ia = ORDER.indexOf(a);
			const ib = ORDER.indexOf(b);
			return (ia === -1 ? 99 : ia) - (ib === -1 ? 99 : ib) || a.localeCompare(b);
		});
	});

	const keysOf = (s: RegisteredShortcut) => (Array.isArray(s.keys) ? s.keys : [s.keys]).slice(0, 2);
</script>

<Dialog bind:open={shortcutHelp.open} title="Keyboard shortcuts" size="lg">
	<div class="grid grid-cols-1 gap-x-8 gap-y-5 pb-2 sm:grid-cols-2">
		{#each groups as [group, items] (group)}
			<section>
				<h3 class="mb-1 text-2xs font-medium text-faint">{group}</h3>
				<ul class="flex flex-col">
					{#each items as shortcut (shortcut.id)}
						<li
							class="flex h-8 items-center justify-between gap-4 border-b border-border last:border-0"
						>
							<span class="truncate text-sm text-fg">{shortcut.description}</span>
							<span class="flex shrink-0 items-center gap-1.5">
								{#each keysOf(shortcut) as binding, i (binding)}
									{#if i > 0}<span class="text-2xs text-faint">or</span>{/if}
									<Kbd keys={binding} />
								{/each}
							</span>
						</li>
					{/each}
				</ul>
			</section>
		{/each}
	</div>
</Dialog>
