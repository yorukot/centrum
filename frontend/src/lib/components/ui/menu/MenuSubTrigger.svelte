<script lang="ts">
	import { DropdownMenu, type DropdownMenuSubTriggerProps, type WithoutChild } from 'bits-ui';
	import { ChevronRight } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import type { IconComponent } from '../types';
	import { cn } from '$lib/utils';
	import { menuIconClass, menuItemClass } from './styles';

	type Props = WithoutChild<Omit<DropdownMenuSubTriggerProps, 'children'>> & {
		icon?: IconComponent;
		hint?: string;
		children?: Snippet;
	};

	let {
		icon: Icon,
		hint,
		class: className,
		ref = $bindable(null),
		children,
		...rest
	}: Props = $props();
</script>

<DropdownMenu.SubTrigger
	bind:ref
	class={cn(menuItemClass, 'data-[state=open]:bg-surface-hover', className)}
	{...rest}
>
	{#if Icon}
		<Icon class={menuIconClass} />
	{/if}
	<span class="min-w-0 flex-1 truncate">{@render children?.()}</span>
	{#if hint}
		<span class="text-xs text-faint">{hint}</span>
	{/if}
	<ChevronRight class="-mr-0.5 size-3.5 text-faint" />
</DropdownMenu.SubTrigger>
