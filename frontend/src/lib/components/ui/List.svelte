<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { HTMLAttributes } from 'svelte/elements';
	import { cn } from '$lib/utils';

	type Props = HTMLAttributes<HTMLDivElement> & {
		/** Accessible name, e.g. "Challenges". */
		label: string;
		children: Snippet;
	};

	let { label, children, class: className, ...rest }: Props = $props();
</script>

<div role="group" aria-label={label} class={cn('flex flex-col', className)} {...rest}>
	{@render children()}
</div>
