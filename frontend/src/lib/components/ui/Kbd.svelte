<script lang="ts">
	import type { Snippet } from 'svelte';
	import { formatBinding, formatBindingText } from '$lib/keyboard/keys';
	import { cn } from '$lib/utils';

	interface Props {
		/** A binding like 'mod+k' or 'g i' — rendered per platform (⌘K / Ctrl K). */
		keys?: string;
		/** Free-form content for a single key cap (used when `keys` is not given). */
		children?: Snippet;
		/** `subtle` caps for tooltips/menus; `solid` caps for docs and the help dialog. */
		variant?: 'solid' | 'subtle';
		class?: string;
	}

	let { keys, children, variant = 'solid', class: className }: Props = $props();

	const chords = $derived(keys ? formatBinding(keys) : []);
	const cap = $derived(
		cn(
			'inline-flex h-[18px] min-w-[18px] items-center justify-center rounded-sm px-1 font-sans text-2xs font-medium leading-none tabular',
			variant === 'solid'
				? 'border border-border bg-bg-muted text-muted'
				: 'bg-surface-active text-muted'
		)
	);
</script>

{#if keys}
	<kbd
		class={cn('inline-flex items-center gap-1 font-sans', className)}
		aria-label={formatBindingText(keys)}
	>
		{#each chords as chord, i (i)}
			{#if i > 0}
				<span class="text-2xs text-faint" aria-hidden="true">then</span>
			{/if}
			<span class="inline-flex items-center gap-0.5" aria-hidden="true">
				{#each chord as label, j (j)}
					<span class={cap}>{label}</span>
				{/each}
			</span>
		{/each}
	</kbd>
{:else}
	<kbd class={cn(cap, className)}>{@render children?.()}</kbd>
{/if}
