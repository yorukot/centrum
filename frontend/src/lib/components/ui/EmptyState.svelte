<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { IconComponent } from './types';
	import { cn } from '$lib/utils';

	interface Props {
		icon?: IconComponent;
		title: string;
		description?: string;
		/** Actions (buttons) under the text. */
		children?: Snippet;
		/** `sm` for inline/panel empty states, `md` for full pages. */
		size?: 'sm' | 'md';
		class?: string;
	}

	let { icon: Icon, title, description, children, size = 'md', class: className }: Props = $props();
</script>

<div
	class={cn(
		'flex flex-col items-center justify-center text-center',
		size === 'md' ? 'gap-3 px-6 py-16' : 'gap-2 px-4 py-8',
		className
	)}
>
	{#if Icon}
		<div
			class={cn(
				'grid place-items-center rounded-lg border border-border bg-bg-subtle text-muted',
				size === 'md' ? 'size-10' : 'size-8'
			)}
		>
			<Icon class={size === 'md' ? 'size-5' : 'size-4'} />
		</div>
	{/if}
	<div class="flex max-w-sm flex-col gap-1">
		<p class={cn('font-medium text-fg', size === 'md' ? 'text-base' : 'text-sm')}>{title}</p>
		{#if description}
			<p class={cn('text-muted', size === 'md' ? 'text-sm' : 'text-xs')}>{description}</p>
		{/if}
	</div>
	{#if children}
		<div class="mt-1 flex items-center gap-2">{@render children()}</div>
	{/if}
</div>
