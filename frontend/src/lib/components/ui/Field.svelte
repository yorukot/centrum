<script lang="ts">
	import type { Snippet } from 'svelte';
	import { cn } from '$lib/utils';

	interface Props {
		label: string;
		/** id of the control the label points to. */
		for?: string;
		/** Helper text under the control. */
		hint?: string;
		/** Error message; replaces the hint and is announced. */
		error?: string | null;
		/** Right side of the label row (e.g. "Forgot password?" link). */
		aside?: Snippet;
		optional?: boolean;
		children: Snippet;
		class?: string;
	}

	let {
		label,
		for: htmlFor,
		hint,
		error,
		aside,
		optional = false,
		children,
		class: className
	}: Props = $props();
</script>

<div class={cn('flex flex-col gap-1.5', className)}>
	<div class="flex items-center justify-between gap-2">
		<label for={htmlFor} class="text-xs font-medium text-fg">
			{label}
			{#if optional}<span class="font-normal text-faint">(optional)</span>{/if}
		</label>
		{@render aside?.()}
	</div>
	{@render children()}
	{#if error}
		<p class="text-xs text-danger" role="alert">{error}</p>
	{:else if hint}
		<p class="text-xs text-muted">{hint}</p>
	{/if}
</div>
