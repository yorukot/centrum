<script lang="ts">
	import type { Snippet } from 'svelte';
	import { cn } from '$lib/utils';

	interface Props {
		/** Component or state name. */
		label: string;
		/** Usage hint shown in mono next to the label. */
		code?: string;
		children: Snippet;
		class?: string;
		/** Remove padding (lists, full-bleed content). */
		flush?: boolean;
	}

	let { label, code, children, class: className, flush = false }: Props = $props();
</script>

<div class="flex min-w-0 flex-col overflow-hidden rounded-lg border border-border">
	<div class="flex h-8 items-center gap-3 border-b border-border bg-bg-subtle px-3">
		<span class="shrink-0 text-xs font-medium whitespace-nowrap text-fg">{label}</span>
		{#if code}<code class="min-w-0 truncate font-mono text-2xs text-faint">{code}</code>{/if}
	</div>
	<div class={cn('min-w-0 bg-bg', !flush && 'flex flex-wrap items-center gap-3 p-4', className)}>
		{@render children()}
	</div>
</div>
